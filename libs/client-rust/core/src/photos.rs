//! Offline-first Photos & Home Videos sync engine, streaming SHA-256 hasher,
//! resumable upload queue (with atomic iOS Live Photo `.MOV`-before-`.HEIC`
//! ordering) and server-verified Free Up Space safety filter (`docs/photos.md`
//! §6–§7).

use std::collections::{HashMap, HashSet};
use std::io::Read;
use std::path::Path;

use aws_lc_rs::digest::{Context, SHA256};
use rusqlite::{Connection, params};
use serde::{Deserialize, Serialize};

use crate::error::Result;

/// One incremental delta record emitted by `PhotoSyncService.StreamDelta`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct PhotoDeltaRecord {
    /// Monotonic update sequence assigned by the server.
    pub seq: i64,
    /// Entity stream name (e.g. `"assets"`, `"albums"`, `"people"`, `"memories"`).
    pub entity: String,
    /// True when this record is a deletion tombstone.
    pub deleted: bool,
    /// UUID of the modified or deleted entity.
    pub entity_id: String,
    /// Owner user ID.
    pub owner_id: String,
    /// Photographer local `YYYYMM` month bucket.
    pub taken_month: i32,
    /// Capture timestamp in Unix seconds.
    pub local_taken_unix: i64,
    /// Display width/height ratio.
    pub aspect_ratio: f32,
    /// Compact feature bitmask (`PhotoTimelineFlags`).
    pub flags: u32,
    /// Compact ThumbHash placeholder bytes.
    pub thumbhash: Vec<u8>,
    /// Serialized entity summary payload.
    pub payload_json: String,
}

/// Cached photo timeline entry stored in local SQLite for instant cold start.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct CachedPhotoAsset {
    /// Asset item UUID.
    pub item_id: String,
    /// Owner user UUID.
    pub owner_id: String,
    /// Photographer local `YYYYMM` month bucket.
    pub taken_month: i32,
    /// Capture timestamp in Unix seconds.
    pub local_taken_unix: i64,
    /// Display width/height ratio.
    pub aspect_ratio: f32,
    /// Compact feature bitmask.
    pub flags: u32,
    /// Compact ThumbHash placeholder bytes.
    pub thumbhash: Vec<u8>,
    /// Serialized entity summary payload.
    pub payload_json: String,
}

/// Upload queue state for mobile/desktop auto-backup.
#[derive(Debug, Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
pub enum UploadQueueState {
    /// Waiting to start uploading.
    Pending,
    /// Currently transferring chunks via IETF resumable upload.
    Uploading,
    /// Successfully uploaded and ingested on the server.
    Uploaded,
    /// Skipped because the server already has the exact SHA-256 content.
    Duplicate,
    /// Failed and waiting for retry backoff.
    Failed,
}

impl UploadQueueState {
    fn as_str(self) -> &'static str {
        match self {
            Self::Pending => "pending",
            Self::Uploading => "uploading",
            Self::Uploaded => "uploaded",
            Self::Duplicate => "duplicate",
            Self::Failed => "failed",
        }
    }

    fn parse(s: &str) -> Self {
        match s {
            "uploading" => Self::Uploading,
            "uploaded" => Self::Uploaded,
            "duplicate" => Self::Duplicate,
            "failed" => Self::Failed,
            _ => Self::Pending,
        }
    }
}

/// One queued mobile/desktop photo or Live Photo upload task.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct PhotoUploadItem {
    /// Local OS asset identifier (e.g. iOS `PHAsset.localIdentifier` or Android MediaStore ID).
    pub device_asset_id: String,
    /// Local file path on the device.
    pub local_path: String,
    /// Original file name sent to the server.
    pub filename: String,
    /// Lowercase hex SHA-256 content digest.
    pub sha256_hex: String,
    /// Total file size in bytes.
    pub file_size: i64,
    /// Last acknowledged byte offset for resumable upload.
    pub upload_offset: i64,
    /// Active server upload session ID.
    pub upload_id: String,
    /// Server-assigned item UUID once uploaded or deduplicated.
    pub server_item_id: String,
    /// Current queue state.
    pub state: UploadQueueState,
    /// When set, this `.HEIC`/`.JPG` still must wait until `depends_on_device_id`
    /// (its companion `.MOV` video) finishes uploading so `live_photo_video_id`
    /// is atomically linked on the server.
    pub depends_on_device_id: String,
    /// True when this file is the companion motion `.MOV` of an Apple Live Photo.
    pub is_live_photo_motion: bool,
    /// Scheduling priority (higher uploads first).
    pub priority: i32,
}

/// Local file candidate for "Free Up Space" on mobile.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LocalBackupCandidate {
    /// Local OS asset identifier.
    pub device_asset_id: String,
    /// Server-assigned item UUID recorded when backed up.
    pub server_item_id: String,
    /// Local SHA-256 hex digest.
    pub sha256_hex: String,
    /// Local file path on the device.
    pub local_path: String,
}

/// Offline SQLite store for Mavio Photos delta sync and mobile auto-backup.
pub struct PhotoSyncStore {
    conn: Connection,
}

impl PhotoSyncStore {
    /// Opens (or creates) a SQLite database at `path` and migrates the photo
    /// sync schema.
    pub fn open(path: &Path) -> Result<Self> {
        let conn = Connection::open(path)?;
        Self::init(conn)
    }

    /// Opens an in-memory SQLite store (used by unit tests).
    pub fn open_in_memory() -> Result<Self> {
        let conn = Connection::open_in_memory()?;
        Self::init(conn)
    }

    fn init(conn: Connection) -> Result<Self> {
        conn.execute_batch(
            "PRAGMA journal_mode = WAL;
             CREATE TABLE IF NOT EXISTS photo_sync_cursors (
                 entity TEXT PRIMARY KEY,
                 last_seq INTEGER NOT NULL DEFAULT 0
             );
             CREATE TABLE IF NOT EXISTS photo_assets_cache (
                 item_id TEXT PRIMARY KEY,
                 owner_id TEXT NOT NULL,
                 taken_month INTEGER NOT NULL,
                 local_taken_unix INTEGER NOT NULL,
                 aspect_ratio REAL NOT NULL,
                 flags INTEGER NOT NULL,
                 thumbhash BLOB NOT NULL,
                 payload_json TEXT NOT NULL
             );
             CREATE INDEX IF NOT EXISTS idx_photo_cache_month
                 ON photo_assets_cache(taken_month DESC, local_taken_unix DESC);
             CREATE TABLE IF NOT EXISTS photo_upload_queue (
                 device_asset_id TEXT PRIMARY KEY,
                 local_path TEXT NOT NULL,
                 filename TEXT NOT NULL,
                 sha256_hex TEXT NOT NULL,
                 file_size INTEGER NOT NULL,
                 upload_offset INTEGER NOT NULL DEFAULT 0,
                 upload_id TEXT NOT NULL DEFAULT '',
                 server_item_id TEXT NOT NULL DEFAULT '',
                 state TEXT NOT NULL DEFAULT 'pending',
                 depends_on_device_id TEXT NOT NULL DEFAULT '',
                 is_live_photo_motion INTEGER NOT NULL DEFAULT 0,
                 priority INTEGER NOT NULL DEFAULT 0
             );",
        )?;
        Ok(Self { conn })
    }

    /// Returns all persisted monotonic entity cursors.
    pub fn cursors(&self) -> Result<HashMap<String, i64>> {
        let mut stmt = self
            .conn
            .prepare("SELECT entity, last_seq FROM photo_sync_cursors")?;
        let rows = stmt.query_map([], |r| Ok((r.get::<_, String>(0)?, r.get::<_, i64>(1)?)))?;
        let mut out = HashMap::new();
        for row in rows {
            let (e, s) = row?;
            out.insert(e, s);
        }
        Ok(out)
    }

    /// Applies a batch of incremental delta records atomically, removing
    /// tombstoned assets and advancing each entity cursor.
    pub fn apply_delta(&mut self, records: &[PhotoDeltaRecord]) -> Result<HashMap<String, i64>> {
        let tx = self.conn.transaction()?;
        let mut advanced: HashMap<String, i64> = HashMap::new();
        for rec in records {
            if rec.entity == "assets" {
                if rec.deleted {
                    tx.execute(
                        "DELETE FROM photo_assets_cache WHERE item_id = ?1",
                        params![rec.entity_id],
                    )?;
                } else {
                    tx.execute(
                        "INSERT INTO photo_assets_cache
                         (item_id, owner_id, taken_month, local_taken_unix, aspect_ratio, flags, thumbhash, payload_json)
                         VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
                         ON CONFLICT(item_id) DO UPDATE SET
                           owner_id = excluded.owner_id,
                           taken_month = excluded.taken_month,
                           local_taken_unix = excluded.local_taken_unix,
                           aspect_ratio = excluded.aspect_ratio,
                           flags = excluded.flags,
                           thumbhash = excluded.thumbhash,
                           payload_json = excluded.payload_json",
                        params![
                            rec.entity_id,
                            rec.owner_id,
                            rec.taken_month,
                            rec.local_taken_unix,
                            rec.aspect_ratio,
                            rec.flags,
                            rec.thumbhash,
                            rec.payload_json,
                        ],
                    )?;
                }
            }
            let entry = advanced.entry(rec.entity.clone()).or_insert(0);
            if rec.seq > *entry {
                *entry = rec.seq;
            }
        }
        for (entity, seq) in &advanced {
            tx.execute(
                "INSERT INTO photo_sync_cursors (entity, last_seq) VALUES (?1, ?2)
                 ON CONFLICT(entity) DO UPDATE SET last_seq = MAX(last_seq, excluded.last_seq)",
                params![entity, seq],
            )?;
        }
        tx.commit()?;
        Ok(advanced)
    }

    /// Lists cached assets for a `YYYYMM` bucket in newest-first order.
    pub fn list_month_assets(&self, month: i32) -> Result<Vec<CachedPhotoAsset>> {
        let mut stmt = self.conn.prepare(
            "SELECT item_id, owner_id, taken_month, local_taken_unix, aspect_ratio, flags, thumbhash, payload_json
             FROM photo_assets_cache
             WHERE taken_month = ?1
             ORDER BY local_taken_unix DESC, item_id DESC",
        )?;
        let rows = stmt.query_map(params![month], |r| {
            Ok(CachedPhotoAsset {
                item_id: r.get(0)?,
                owner_id: r.get(1)?,
                taken_month: r.get(2)?,
                local_taken_unix: r.get(3)?,
                aspect_ratio: r.get(4)?,
                flags: r.get(5)?,
                thumbhash: r.get(6)?,
                payload_json: r.get(7)?,
            })
        })?;
        let mut out = Vec::new();
        for r in rows {
            out.push(r?);
        }
        Ok(out)
    }

    /// Enqueues a single media file for auto-backup.
    pub fn enqueue_upload(&self, item: &PhotoUploadItem) -> Result<()> {
        self.conn.execute(
            "INSERT INTO photo_upload_queue
             (device_asset_id, local_path, filename, sha256_hex, file_size, upload_offset, upload_id, server_item_id, state, depends_on_device_id, is_live_photo_motion, priority)
             VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12)
             ON CONFLICT(device_asset_id) DO NOTHING",
            params![
                item.device_asset_id,
                item.local_path,
                item.filename,
                item.sha256_hex,
                item.file_size,
                item.upload_offset,
                item.upload_id,
                item.server_item_id,
                item.state.as_str(),
                item.depends_on_device_id,
                i32::from(item.is_live_photo_motion),
                item.priority,
            ],
        )?;
        Ok(())
    }

    /// Enqueues an Apple Live Photo pair so the companion `.MOV` video always
    /// uploads FIRST (higher priority, `is_live_photo_motion = true`) and the
    /// `.HEIC`/`.JPG` still waits until the `.MOV` receives a `server_item_id`.
    pub fn enqueue_live_photo(
        &self,
        mut still: PhotoUploadItem,
        mut motion_video: PhotoUploadItem,
    ) -> Result<()> {
        motion_video.is_live_photo_motion = true;
        motion_video.priority = still.priority + 10;
        still.depends_on_device_id = motion_video.device_asset_id.clone();
        self.enqueue_upload(&motion_video)?;
        self.enqueue_upload(&still)?;
        Ok(())
    }

    /// Returns the next ready upload task whose prerequisite (if any) has
    /// already finished uploading, ordered by priority DESC.
    pub fn next_ready_upload(&self) -> Result<Option<PhotoUploadItem>> {
        let mut stmt = self.conn.prepare(
            "SELECT q.device_asset_id, q.local_path, q.filename, q.sha256_hex, q.file_size,
                    q.upload_offset, q.upload_id, q.server_item_id, q.state,
                    q.depends_on_device_id, q.is_live_photo_motion, q.priority
             FROM photo_upload_queue q
             LEFT JOIN photo_upload_queue dep ON dep.device_asset_id = q.depends_on_device_id
             WHERE q.state IN ('pending', 'uploading')
               AND (q.depends_on_device_id = '' OR dep.state IN ('uploaded', 'duplicate'))
             ORDER BY q.priority DESC, q.device_asset_id ASC
             LIMIT 1",
        )?;
        let mut rows = stmt.query_map([], |r| {
            Ok(PhotoUploadItem {
                device_asset_id: r.get(0)?,
                local_path: r.get(1)?,
                filename: r.get(2)?,
                sha256_hex: r.get(3)?,
                file_size: r.get(4)?,
                upload_offset: r.get(5)?,
                upload_id: r.get(6)?,
                server_item_id: r.get(7)?,
                state: UploadQueueState::parse(&r.get::<_, String>(8)?),
                depends_on_device_id: r.get(9)?,
                is_live_photo_motion: r.get::<_, i32>(10)? != 0,
                priority: r.get(11)?,
            })
        })?;
        if let Some(row) = rows.next() {
            return Ok(Some(row?));
        }
        Ok(None)
    }

    /// Updates the resumable upload byte offset and server upload ID.
    pub fn update_upload_progress(
        &self,
        device_asset_id: &str,
        upload_id: &str,
        offset: i64,
    ) -> Result<()> {
        self.conn.execute(
            "UPDATE photo_upload_queue
             SET state = 'uploading', upload_id = ?2, upload_offset = ?3
             WHERE device_asset_id = ?1",
            params![device_asset_id, upload_id, offset],
        )?;
        Ok(())
    }

    /// Marks an upload task completed (or deduplicated) with its server item ID.
    pub fn mark_upload_done(
        &self,
        device_asset_id: &str,
        server_item_id: &str,
        duplicate: bool,
    ) -> Result<()> {
        let state = if duplicate {
            UploadQueueState::Duplicate
        } else {
            UploadQueueState::Uploaded
        };
        self.conn.execute(
            "UPDATE photo_upload_queue
             SET state = ?2, server_item_id = ?3
             WHERE device_asset_id = ?1",
            params![device_asset_id, state.as_str(), server_item_id],
        )?;
        Ok(())
    }

    /// Looks up the `server_item_id` of a finished dependency (used by a Live
    /// Photo still to populate `X-Mavio-Live-Photo-Video-Id`).
    pub fn resolved_dependency_server_id(&self, device_asset_id: &str) -> Result<Option<String>> {
        let mut stmt = self.conn.prepare(
            "SELECT server_item_id FROM photo_upload_queue
             WHERE device_asset_id = ?1 AND state IN ('uploaded', 'duplicate') AND server_item_id != ''",
        )?;
        let mut rows = stmt.query_map(params![device_asset_id], |r| r.get::<_, String>(0))?;
        if let Some(row) = rows.next() {
            return Ok(Some(row?));
        }
        Ok(None)
    }
}

/// Streams a reader in 64 KiB chunks and returns lowercase hex SHA-256 without
/// loading large 4K home videos into memory.
pub fn hash_reader_sha256<R: Read>(mut reader: R) -> std::io::Result<String> {
    let mut ctx = Context::new(&SHA256);
    let mut buf = [0u8; 64 * 1024];
    loop {
        let n = reader.read(&mut buf)?;
        if n == 0 {
            break;
        }
        ctx.update(&buf[..n]);
    }
    let digest = ctx.finish();
    let mut out = String::with_capacity(64);
    for b in digest.as_ref() {
        use std::fmt::Write;
        let _ = write!(&mut out, "{b:02x}");
    }
    Ok(out)
}

/// Filters local backup candidates against the server's `VerifyBackedUpAssets`
/// response. Only candidates whose `server_item_id` is explicitly confirmed in
/// `verified_server_ids` and whose `sha256_hex` is non-empty are safe to delete
/// locally during "Free Up Space".
pub fn filter_verified_for_free_up_space<'a>(
    candidates: &'a [LocalBackupCandidate],
    verified_server_ids: &[String],
) -> Vec<&'a LocalBackupCandidate> {
    let ok_set: HashSet<&str> = verified_server_ids.iter().map(String::as_str).collect();
    candidates
        .iter()
        .filter(|c| !c.sha256_hex.is_empty() && ok_set.contains(c.server_item_id.as_str()))
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn delta_sync_upserts_and_deletes_with_tombstones() {
        let mut store = PhotoSyncStore::open_in_memory().unwrap();
        let batch1 = vec![
            PhotoDeltaRecord {
                seq: 10,
                entity: "assets".into(),
                deleted: false,
                entity_id: "asset-1".into(),
                owner_id: "alice".into(),
                taken_month: 202606,
                local_taken_unix: 1_780_000_000,
                aspect_ratio: 1.5,
                flags: 1,
                thumbhash: vec![1, 2, 3],
                payload_json: "{}".into(),
            },
            PhotoDeltaRecord {
                seq: 12,
                entity: "assets".into(),
                deleted: false,
                entity_id: "asset-2".into(),
                owner_id: "alice".into(),
                taken_month: 202606,
                local_taken_unix: 1_780_000_500,
                aspect_ratio: 1.33,
                flags: 0,
                thumbhash: vec![4, 5, 6],
                payload_json: "{}".into(),
            },
        ];
        store.apply_delta(&batch1).unwrap();
        assert_eq!(store.cursors().unwrap().get("assets"), Some(&12));
        let items = store.list_month_assets(202606).unwrap();
        assert_eq!(items.len(), 2);
        assert_eq!(items[0].item_id, "asset-2"); // newest first

        // Apply tombstone deletion for asset-1.
        let batch2 = vec![PhotoDeltaRecord {
            seq: 15,
            entity: "assets".into(),
            deleted: true,
            entity_id: "asset-1".into(),
            owner_id: "alice".into(),
            taken_month: 0,
            local_taken_unix: 0,
            aspect_ratio: 0.0,
            flags: 0,
            thumbhash: vec![],
            payload_json: String::new(),
        }];
        store.apply_delta(&batch2).unwrap();
        assert_eq!(store.cursors().unwrap().get("assets"), Some(&15));
        let remaining = store.list_month_assets(202606).unwrap();
        assert_eq!(remaining.len(), 1);
        assert_eq!(remaining[0].item_id, "asset-2");
    }

    #[test]
    fn live_photo_uploads_motion_video_before_still() {
        let store = PhotoSyncStore::open_in_memory().unwrap();
        let still = PhotoUploadItem {
            device_asset_id: "ios-heic-1".into(),
            local_path: "/photos/IMG_0001.HEIC".into(),
            filename: "IMG_0001.HEIC".into(),
            sha256_hex: "aaaa".into(),
            file_size: 2_000_000,
            upload_offset: 0,
            upload_id: String::new(),
            server_item_id: String::new(),
            state: UploadQueueState::Pending,
            depends_on_device_id: String::new(),
            is_live_photo_motion: false,
            priority: 1,
        };
        let motion = PhotoUploadItem {
            device_asset_id: "ios-mov-1".into(),
            local_path: "/photos/IMG_0001.MOV".into(),
            filename: "IMG_0001.MOV".into(),
            sha256_hex: "bbbb".into(),
            file_size: 4_000_000,
            upload_offset: 0,
            upload_id: String::new(),
            server_item_id: String::new(),
            state: UploadQueueState::Pending,
            depends_on_device_id: String::new(),
            is_live_photo_motion: true,
            priority: 1,
        };
        store.enqueue_live_photo(still, motion).unwrap();

        // Only the MOV is ready first; HEIC is blocked until MOV finishes.
        let first = store.next_ready_upload().unwrap().unwrap();
        assert_eq!(first.device_asset_id, "ios-mov-1");
        assert!(first.is_live_photo_motion);

        store
            .update_upload_progress("ios-mov-1", "up-1", 2_000_000)
            .unwrap();
        store
            .mark_upload_done("ios-mov-1", "srv-mov-id", false)
            .unwrap();

        // Now the HEIC still is unblocked and can link live_photo_video_id.
        let second = store.next_ready_upload().unwrap().unwrap();
        assert_eq!(second.device_asset_id, "ios-heic-1");
        assert_eq!(
            store
                .resolved_dependency_server_id(&second.depends_on_device_id)
                .unwrap()
                .as_deref(),
            Some("srv-mov-id")
        );
    }

    #[test]
    fn streaming_sha256_and_free_up_space_verification() {
        let hash = hash_reader_sha256(b"hello mavio photos".as_slice()).unwrap();
        assert_eq!(hash.len(), 64);

        let candidates = vec![
            LocalBackupCandidate {
                device_asset_id: "d1".into(),
                server_item_id: "s1".into(),
                sha256_hex: hash.clone(),
                local_path: "/a.jpg".into(),
            },
            LocalBackupCandidate {
                device_asset_id: "d2".into(),
                server_item_id: "s2".into(),
                sha256_hex: "deadbeef".into(),
                local_path: "/b.jpg".into(),
            },
            LocalBackupCandidate {
                device_asset_id: "d3".into(),
                server_item_id: "s3".into(),
                sha256_hex: String::new(),
                local_path: "/c.jpg".into(),
            },
        ];
        let safe = filter_verified_for_free_up_space(&candidates, &["s1".into(), "s3".into()]);
        assert_eq!(safe.len(), 1);
        assert_eq!(safe[0].device_asset_id, "d1");
    }
}
