//! Shared cross-platform music playback queue state machine, precache window
//! planner, source binding, and collaborative Music Jam client (`docs/music.md`).
//!
//! Native apps (Apple, Android, Desktop, TV) use this module through UniFFI so
//! mixed local + streaming queues, repeat/shuffle transitions, lookahead
//! pre-caching (3–5 upcoming tracks), and Jam room sync behave identically
//! across every platform.

use std::collections::HashSet;
use std::time::{SystemTime, UNIX_EPOCH};

use buffa_types::google::protobuf::Duration as ProtoDuration;
use mavio_api::proto::mavio::library::v1::ImageKind;
use mavio_api::proto::mavio::music::v1::{
    AddJamQueueTrackRequest, BindTrackSourceRequest, CreateJamSessionRequest, GetJamSessionRequest,
    GetMixedPlayQueueRequest, JamSession, JoinJamSessionRequest, LeaveJamSessionRequest,
    ListOnlineMusicVideosRequest, MixedPlaylistEntry, MixedPlaylistEntryInput, OnlineMusicTrack,
    OnlineMusicVideo, RemoveJamQueueTrackRequest, ResolveOnlineMusicVideoRequest,
    SaveMixedPlayQueueRequest, SearchOnlineMusicRequest, UpdateJamPlaybackRequest,
};

use crate::client::Core;
use crate::connection::Connection;
use crate::error::Result;
use crate::view;

/// Active playback surface for a music queue (`audio` studio track vs `mv` video).
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub enum MusicPlaybackMode {
    /// Standard audio track playback.
    #[default]
    Audio,
    /// Music Video playback mode (with Song <-> MV switching).
    Mv,
}

impl MusicPlaybackMode {
    /// Parses the wire representation (`"mv"` vs `"audio"` / `""`).
    pub fn from_wire(s: &str) -> Self {
        if s.eq_ignore_ascii_case("mv") {
            Self::Mv
        } else {
            Self::Audio
        }
    }

    /// Serializes to the wire representation.
    pub fn as_wire(self) -> &'static str {
        match self {
            Self::Audio => "audio",
            Self::Mv => "mv",
        }
    }
}

/// Music Video metadata item returned by `Core::list_online_music_videos`.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct MusicVideoItem {
    /// Owning plugin ID (`"local"` for local/cloud KindMusicVideo items).
    pub plugin_id: String,
    /// Display name of the platform or `"Local"`.
    pub plugin_name: String,
    /// Platform MV ID or local item ID.
    pub mv_id: String,
    /// Video title.
    pub title: String,
    /// Artist display string.
    pub artist: String,
    /// 16:9 thumbnail or artwork URL.
    pub cover_url: String,
    /// Duration in milliseconds.
    pub duration_ms: i64,
    /// Resolution badge (`"4K"`, `"1080p"`, etc.).
    pub resolution_label: String,
    /// Version kind (`"mv"`, `"live"`, `"concert"`).
    pub video_kind: String,
    /// Matched authorized local/cloud `KindMusicVideo` item ID, if any.
    pub local_item_id: String,
    /// Optional paired audio track ID on the same platform.
    pub track_id: String,
}

impl MusicVideoItem {
    fn from_proto(v: &OnlineMusicVideo) -> Self {
        Self {
            plugin_id: v.plugin_id.clone().unwrap_or_default(),
            plugin_name: v.plugin_name.clone().unwrap_or_default(),
            mv_id: v.mv_id.clone().unwrap_or_default(),
            title: v.title.clone().unwrap_or_default(),
            artist: v.artist.clone().unwrap_or_default(),
            cover_url: v.cover_url.clone().unwrap_or_default(),
            duration_ms: v.duration_ms.unwrap_or(0),
            resolution_label: v.resolution_label.clone().unwrap_or_default(),
            video_kind: v.video_kind.clone().unwrap_or_default(),
            local_item_id: v.local_item_id.clone().unwrap_or_default(),
            track_id: v.track_id.clone().unwrap_or_default(),
        }
    }
}

/// One selectable quality tier of a resolved Music Video.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct MusicVideoQualityOption {
    /// Vertical height in pixels (e.g., 480, 720, 1080, 2160).
    pub height: i32,
    /// Display label (`"1080p"`, `"4K"`, etc.).
    pub label: String,
    /// Video codec hint (`"h264"`, `"vp9"`, `"av1"`).
    pub codec: String,
    /// Approximate bitrate in kbps.
    pub bitrate_kbps: i32,
}

/// Resolved playback target returned by `Core::resolve_online_music_video`.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ResolvedMusicVideo {
    /// Non-empty when an authorized local/cloud item backs this playback.
    pub local_item_id: String,
    /// Server-relative stream path (`/music/video/<grant>` or `/music/stream/<grant>` when audio-only).
    pub stream_path: String,
    /// `"progressive"`, `"hls"`, `"dash_separate"`, or `"audio_only"`.
    pub stream_kind: String,
    /// MIME content type.
    pub content_type: String,
    /// Vertical resolution in pixels.
    pub height: i32,
    /// Resolution badge (`"1080p"`, `"4K"`, etc.).
    pub resolution_label: String,
    /// Duration in milliseconds.
    pub duration_ms: i64,
    /// Source display label.
    pub source_name: String,
    /// Separate audio track path for `dash_separate` streams (`/music/video/<grant>/audio`).
    pub audio_stream_path: String,
    /// Available quality tiers for resolution switching.
    pub qualities: Vec<MusicVideoQualityOption>,
}

/// Repeat behavior of a music queue.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub enum MusicRepeatMode {
    /// Play to the end of the queue and stop.
    #[default]
    Off,
    /// Loop the entire queue continuously.
    All,
    /// Repeat the active track continuously.
    One,
}

impl MusicRepeatMode {
    /// Parses the server's repeat mode string (`""`, `"all"`, `"one"`).
    pub fn from_wire(s: &str) -> Self {
        match s {
            "one" => Self::One,
            "all" => Self::All,
            _ => Self::Off,
        }
    }

    /// Serializes to the server's wire string.
    pub fn as_wire(self) -> &'static str {
        match self {
            Self::Off => "",
            Self::All => "all",
            Self::One => "one",
        }
    }

    /// Cycles `Off -> All -> One -> Off`.
    pub fn next(self) -> Self {
        match self {
            Self::Off => Self::All,
            Self::All => Self::One,
            Self::One => Self::Off,
        }
    }
}

/// Unified local/cloud + online streaming track entry in a mixed queue.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct MusicQueueEntry {
    /// Server-assigned queue/Jam entry ID (used for `remove_jam_queue_track`).
    pub entry_id: String,
    /// Local library item UUID when the track is in the user's library.
    pub item_id: String,
    /// Streaming plugin ID (e.g. `dev.mavio.music-qq`), empty for local-only tracks.
    pub plugin_id: String,
    /// Human-readable streaming platform name.
    pub plugin_name: String,
    /// Platform external ID key (e.g. `qqmusic`, `netease`, `youtube`).
    pub external_id_key: String,
    /// Platform-specific track identifier.
    pub external_id: String,
    /// Track title.
    pub title: String,
    /// Artist display string.
    pub artist: String,
    /// Album title.
    pub album: String,
    /// Cover artwork URL or path.
    pub cover_url: String,
    /// Track duration in milliseconds.
    pub duration_ms: i64,
    /// Matched local lossless library item ID when an online track also exists locally.
    pub local_item_id: String,
    /// Whether the track is currently flagged unavailable on its origin platform.
    pub unavailable: bool,
    /// Entry media type (`"audio"` or `"video"`).
    pub media_type: String,
    /// Associated streaming MV ID, if known.
    pub mv_id: String,
    /// Matched authorized local `KindMusicVideo` item ID, if known.
    pub local_mv_item_id: String,
}

impl MusicQueueEntry {
    /// Stable deduplication / cache key for this entry.
    pub fn cache_key(&self) -> String {
        if !self.item_id.is_empty() {
            return format!("local:{}", self.item_id);
        }
        format!("online:{}:{}", self.plugin_id, self.external_id)
    }

    /// Reports whether this entry represents an online streaming track.
    pub fn is_online(&self) -> bool {
        self.item_id.is_empty() && !self.plugin_id.is_empty() && !self.external_id.is_empty()
    }

    fn from_online_proto(tr: &OnlineMusicTrack) -> Self {
        Self {
            entry_id: String::new(),
            item_id: String::new(),
            plugin_id: tr.plugin_id.clone().unwrap_or_default(),
            plugin_name: tr.plugin_name.clone().unwrap_or_default(),
            external_id_key: tr.external_id_key.clone().unwrap_or_default(),
            external_id: tr.external_id.clone().unwrap_or_default(),
            title: tr.title.clone().unwrap_or_default(),
            artist: tr.artist.clone().unwrap_or_default(),
            album: tr.album.clone().unwrap_or_default(),
            cover_url: tr.cover_url.clone().unwrap_or_default(),
            duration_ms: tr.duration_ms.unwrap_or(0),
            local_item_id: tr.local_item_id.clone().unwrap_or_default(),
            unavailable: tr.unavailable.unwrap_or(false),
            media_type: if tr.is_video.unwrap_or(false) {
                "video".to_owned()
            } else {
                "audio".to_owned()
            },
            mv_id: tr.mv_id.clone().unwrap_or_default(),
            local_mv_item_id: tr.local_mv_item_id.clone().unwrap_or_default(),
        }
    }

    fn from_mixed_proto(conn: &Connection, entry: &MixedPlaylistEntry) -> Option<Self> {
        if entry.is_local.unwrap_or(false) && entry.item.is_set() {
            let it = entry.item.as_option()?;
            let dur_ms = it
                .runtime
                .as_option()
                .map(|d| d.seconds * 1000 + i64::from(d.nanos) / 1_000_000)
                .unwrap_or(0);
            let id = it.id.clone().unwrap_or_default();
            let cover_url = view::artwork(conn, it, ImageKind::IMAGE_KIND_PRIMARY)
                .map(|a| a.url)
                .unwrap_or_default();
            return Some(Self {
                item_id: id.clone(),
                title: it.name.clone().unwrap_or_default(),
                artist: it.artists.join(", "),
                album: it.album_name.clone().unwrap_or_default(),
                cover_url,
                duration_ms: dur_ms,
                local_item_id: id,
                media_type: entry
                    .media_type
                    .clone()
                    .unwrap_or_else(|| "audio".to_owned()),
                mv_id: entry.mv_id.clone().unwrap_or_default(),
                ..Default::default()
            });
        }
        entry.online_track.as_option().map(|tr| {
            let mut out = Self::from_online_proto(tr);
            if let Some(mt) = entry.media_type.as_deref()
                && !mt.is_empty()
            {
                out.media_type = mt.to_owned();
            }
            if let Some(mv) = entry.mv_id.as_deref()
                && !mv.is_empty()
            {
                out.mv_id = mv.to_owned();
            }
            out
        })
    }

    fn to_mixed_input(&self) -> MixedPlaylistEntryInput {
        let media_type = if self.media_type.is_empty() {
            None
        } else {
            Some(self.media_type.clone())
        };
        let mv_id = if self.mv_id.is_empty() {
            None
        } else {
            Some(self.mv_id.clone())
        };
        if !self.item_id.is_empty() {
            return MixedPlaylistEntryInput {
                item_id: Some(self.item_id.clone()),
                media_type,
                mv_id,
                ..Default::default()
            };
        }
        MixedPlaylistEntryInput {
            online_track: OnlineMusicTrack {
                plugin_id: Some(self.plugin_id.clone()),
                plugin_name: Some(self.plugin_name.clone()),
                external_id_key: Some(self.external_id_key.clone()),
                external_id: Some(self.external_id.clone()),
                title: Some(self.title.clone()),
                artist: Some(self.artist.clone()),
                album: Some(self.album.clone()),
                cover_url: Some(self.cover_url.clone()),
                duration_ms: Some(self.duration_ms),
                local_item_id: Some(self.local_item_id.clone()),
                unavailable: Some(self.unavailable),
                mv_id: mv_id.clone(),
                is_video: Some(self.media_type == "video"),
                local_mv_item_id: if self.local_mv_item_id.is_empty() {
                    None
                } else {
                    Some(self.local_mv_item_id.clone())
                },
                ..Default::default()
            }
            .into(),
            media_type,
            mv_id,
            ..Default::default()
        }
    }
}

/// Cross-platform mixed music queue state machine.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct MusicQueueState {
    /// Ordered entries in the active queue.
    pub entries: Vec<MusicQueueEntry>,
    /// Index of the active track (`0..entries.len()` when non-empty).
    pub current_index: usize,
    /// Whether shuffle order is active.
    pub shuffle: bool,
    /// Active repeat behavior.
    pub repeat: MusicRepeatMode,
    /// Active playback mode (`Audio` vs `Mv`).
    pub playback_mode: MusicPlaybackMode,
    /// Runtime-seeded cursor for shuffle stepping.
    shuffle_seed: u64,
    /// History of played indices in shuffle mode so `previous()` rewinds cleanly.
    shuffle_history: Vec<usize>,
}

impl MusicQueueState {
    /// Replaces the queue with `entries` and activates `start_index`.
    pub fn set_queue(&mut self, entries: Vec<MusicQueueEntry>, start_index: usize) {
        self.entries = entries;
        self.shuffle_history.clear();
        self.current_index = if self.entries.is_empty() {
            0
        } else {
            start_index.min(self.entries.len() - 1)
        };
    }

    /// Appends entries to the tail of the queue.
    pub fn enqueue(&mut self, mut entries: Vec<MusicQueueEntry>) {
        self.entries.append(&mut entries);
    }

    /// Inserts entries right after the currently playing track.
    pub fn insert_next(&mut self, entries: Vec<MusicQueueEntry>) {
        if self.entries.is_empty() {
            self.set_queue(entries, 0);
            return;
        }
        let pos = (self.current_index + 1).min(self.entries.len());
        self.entries.splice(pos..pos, entries);
    }

    /// Removes the track at `idx`, keeping `current_index` pointed at the active track.
    pub fn remove_at(&mut self, idx: usize) {
        if idx >= self.entries.len() {
            return;
        }
        self.entries.remove(idx);
        if self.entries.is_empty() {
            self.current_index = 0;
        } else if idx < self.current_index {
            self.current_index -= 1;
        } else if self.current_index >= self.entries.len() {
            self.current_index = self.entries.len() - 1;
        }
    }

    /// Reorders a track from `from` to `to`, keeping `current_index` synchronized.
    pub fn move_item(&mut self, from: usize, to: usize) {
        if from >= self.entries.len() || to >= self.entries.len() || from == to {
            return;
        }
        let item = self.entries.remove(from);
        self.entries.insert(to, item);
        if self.current_index == from {
            self.current_index = to;
        } else if from < self.current_index && to >= self.current_index {
            self.current_index -= 1;
        } else if from > self.current_index && to <= self.current_index {
            self.current_index += 1;
        }
    }

    /// Empties the queue and resets index to 0.
    pub fn clear(&mut self) {
        self.entries.clear();
        self.shuffle_history.clear();
        self.current_index = 0;
    }

    /// Returns the currently active entry, if any.
    pub fn current(&self) -> Option<&MusicQueueEntry> {
        self.entries.get(self.current_index)
    }

    /// Advances to the next playable track.
    ///
    /// Returns `Some(entry)` when playback should continue on the new (or
    /// repeated) track, or `None` when the queue reached its end with repeat off.
    pub fn advance(&mut self, natural_end: bool) -> Option<&MusicQueueEntry> {
        let len = self.entries.len();
        if len == 0 {
            return None;
        }
        if natural_end && self.repeat == MusicRepeatMode::One {
            return self.current();
        }
        if self.shuffle && len > 1 {
            let playable: Vec<usize> = self
                .entries
                .iter()
                .enumerate()
                .filter(|(i, e)| {
                    *i != self.current_index && (!e.unavailable || !e.local_item_id.is_empty())
                })
                .map(|(i, _)| i)
                .collect();
            if playable.is_empty() {
                return None;
            }
            if self.shuffle_seed == 0 {
                self.shuffle_seed = SystemTime::now()
                    .duration_since(UNIX_EPOCH)
                    .map(|d| d.as_nanos() as u64)
                    .unwrap_or(0x9e37_79b9_7f4a_7c15)
                    | 1;
            }
            // Prefer unvisited playable tracks before repeating recent history.
            let unvisited: Vec<usize> = playable
                .iter()
                .copied()
                .filter(|idx| !self.shuffle_history.contains(idx))
                .collect();
            let pool = if unvisited.is_empty() {
                &playable
            } else {
                &unvisited
            };
            self.shuffle_seed = self
                .shuffle_seed
                .wrapping_mul(6_364_136_223_846_793_005)
                .wrapping_add(1_442_695_040_888_963_407);
            let next = pool[(self.shuffle_seed >> 16) as usize % pool.len()];
            self.shuffle_history.push(self.current_index);
            if self.shuffle_history.len() > 64 {
                self.shuffle_history.remove(0);
            }
            self.current_index = next;
            return self.current();
        }

        let mut cand = self.current_index + 1;
        for _ in 0..len {
            if cand >= len {
                if self.repeat == MusicRepeatMode::All {
                    cand = 0;
                } else {
                    return None;
                }
            }
            let entry = &self.entries[cand];
            if !entry.unavailable || !entry.local_item_id.is_empty() {
                self.current_index = cand;
                return self.current();
            }
            cand += 1;
        }
        None
    }

    /// Moves to the previous track unless `position_ms > 3000` (which restarts
    /// the current track, returning it unchanged).
    pub fn previous(&mut self, position_ms: i64) -> Option<&MusicQueueEntry> {
        if self.entries.is_empty() {
            return None;
        }
        if position_ms > 3000 {
            return self.current();
        }
        if self.shuffle {
            while let Some(prev) = self.shuffle_history.pop() {
                if prev < self.entries.len() {
                    self.current_index = prev;
                    return self.current();
                }
            }
        }
        if self.current_index > 0 {
            self.current_index -= 1;
        } else if self.repeat == MusicRepeatMode::All {
            self.current_index = self.entries.len() - 1;
        }
        self.current()
    }

    /// Returns the next `lookahead` (typically 3–5) upcoming tracks that should
    /// be pre-cached/pre-buffered on native clients, excluding unavailable
    /// tracks without a local copy and any keys present in `already_cached`.
    pub fn precache_window(
        &self,
        lookahead: usize,
        already_cached: &HashSet<String>,
    ) -> Vec<MusicQueueEntry> {
        let len = self.entries.len();
        if len <= 1 || lookahead == 0 {
            return Vec::new();
        }
        let mut out = Vec::with_capacity(lookahead);
        let mut seen = HashSet::new();
        for offset in 1..len {
            if out.len() >= lookahead {
                break;
            }
            let idx = self.current_index + offset;
            let wrapped = if idx < len {
                idx
            } else if self.repeat == MusicRepeatMode::All {
                idx % len
            } else {
                break;
            };
            let entry = &self.entries[wrapped];
            if entry.unavailable && entry.local_item_id.is_empty() {
                continue;
            }
            let key = entry.cache_key();
            if already_cached.contains(&key) || !seen.insert(key) {
                continue;
            }
            out.push(entry.clone());
        }
        out
    }
}

/// Summary of a collaborative Music Jam room.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct JamRoom {
    /// Short 6-character join code.
    pub code: String,
    /// Display name of the Jam room.
    pub name: String,
    /// Host user ID.
    pub host_user_id: String,
    /// Host display name.
    pub host_name: String,
    /// Active participant display names.
    pub participant_names: Vec<String>,
    /// Shared mixed queue entries.
    pub queue: Vec<MusicQueueEntry>,
    /// Currently playing queue index.
    pub current_index: i32,
    /// Whether playback is currently running.
    pub playing: bool,
    /// Synchronized playback position in milliseconds.
    pub position_ms: i64,
}

impl JamRoom {
    fn from_proto(conn: Option<&Connection>, s: &JamSession) -> Self {
        let participant_names = s
            .participants
            .iter()
            .map(|p| p.user_name.clone().unwrap_or_default())
            .collect();
        let queue = s
            .queue
            .iter()
            .filter_map(|e| {
                let entry_id = e.id.clone().unwrap_or_default();
                if let Some(it) = e.item.as_option() {
                    let dur_ms = it
                        .runtime
                        .as_option()
                        .map(|d| d.seconds * 1000 + i64::from(d.nanos) / 1_000_000)
                        .unwrap_or(0);
                    let id = it
                        .id
                        .clone()
                        .or_else(|| e.item_id.clone())
                        .unwrap_or_default();
                    let cover_url = conn
                        .and_then(|c| view::artwork(c, it, ImageKind::IMAGE_KIND_PRIMARY))
                        .map(|a| a.url)
                        .unwrap_or_default();
                    return Some(MusicQueueEntry {
                        entry_id,
                        item_id: id.clone(),
                        title: it.name.clone().unwrap_or_default(),
                        artist: it.artists.join(", "),
                        album: it.album_name.clone().unwrap_or_default(),
                        cover_url,
                        duration_ms: dur_ms,
                        local_item_id: id,
                        ..Default::default()
                    });
                }
                if let Some(id) = e.item_id.as_deref().filter(|s| !s.is_empty()) {
                    return Some(MusicQueueEntry {
                        entry_id,
                        item_id: id.to_owned(),
                        local_item_id: id.to_owned(),
                        ..Default::default()
                    });
                }
                e.online_track.as_option().map(|tr| {
                    let mut entry = MusicQueueEntry::from_online_proto(tr);
                    entry.entry_id = entry_id;
                    entry
                })
            })
            .collect();
        Self {
            code: s.code.clone().unwrap_or_default(),
            name: s.name.clone().unwrap_or_default(),
            host_user_id: s.host_user_id.clone().unwrap_or_default(),
            host_name: s.host_name.clone().unwrap_or_default(),
            participant_names,
            queue,
            current_index: s.current_index.unwrap_or(0),
            playing: s.playing.unwrap_or(false),
            position_ms: s.position_ms.unwrap_or(0),
        }
    }
}

impl Core {
    /// Loads the caller's persisted cross-device mixed music queue from `server_id`.
    pub async fn load_mixed_play_queue(
        &self,
        server_id: &str,
        device_id: &str,
    ) -> Result<MusicQueueState> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_library()
            .get_mixed_play_queue(GetMixedPlayQueueRequest {
                device_id: Some(device_id.to_owned()),
                ..Default::default()
            })
            .await?
            .into_owned();
        let mut state = MusicQueueState::default();
        if let Some(q) = resp.queue.as_option() {
            let entries: Vec<MusicQueueEntry> = q
                .entries
                .iter()
                .filter_map(|e| MusicQueueEntry::from_mixed_proto(&conn, e))
                .collect();
            let idx = usize::try_from(q.current_index.unwrap_or(0)).unwrap_or(0);
            state.set_queue(entries, idx);
            state.shuffle = q.shuffle.unwrap_or(false);
            state.repeat = MusicRepeatMode::from_wire(q.repeat_mode.as_deref().unwrap_or_default());
            state.playback_mode =
                MusicPlaybackMode::from_wire(q.playback_mode.as_deref().unwrap_or_default());
        }
        Ok(state)
    }

    /// Persists the caller's cross-device mixed music queue to `server_id`.
    pub async fn save_mixed_play_queue(
        &self,
        server_id: &str,
        device_id: &str,
        state: &MusicQueueState,
        position_ms: i64,
    ) -> Result<()> {
        let conn = self.servers().connection(server_id)?;
        let entries = state
            .entries
            .iter()
            .take(200)
            .map(MusicQueueEntry::to_mixed_input)
            .collect();
        let pos = ProtoDuration {
            seconds: position_ms.max(0) / 1000,
            nanos: ((position_ms.max(0) % 1000) * 1_000_000) as i32,
            ..Default::default()
        };
        conn.music_library()
            .save_mixed_play_queue(SaveMixedPlayQueueRequest {
                device_id: Some(device_id.to_owned()),
                entries,
                current_index: Some(i32::try_from(state.current_index).unwrap_or(0)),
                position: pos.into(),
                shuffle: Some(state.shuffle),
                repeat_mode: Some(state.repeat.as_wire().to_owned()),
                playback_mode: Some(state.playback_mode.as_wire().to_owned()),
                ..Default::default()
            })
            .await?;
        Ok(())
    }

    /// Searches online streaming platforms connected to `server_id`.
    pub async fn search_online_music(
        &self,
        server_id: &str,
        query: &str,
    ) -> Result<Vec<MusicQueueEntry>> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_discover()
            .search_online_music(SearchOnlineMusicRequest {
                query: Some(query.to_owned()),
                ..Default::default()
            })
            .await?
            .into_owned();
        Ok(resp
            .tracks
            .iter()
            .map(MusicQueueEntry::from_online_proto)
            .collect())
    }

    /// Lists local/cloud and streaming Music Videos from `server_id`.
    #[allow(clippy::too_many_arguments)]
    pub async fn list_online_music_videos(
        &self,
        server_id: &str,
        plugin_id: &str,
        artist_id: &str,
        title: &str,
        artist: &str,
        browse_kind: &str,
        limit: i32,
        language: &str,
    ) -> Result<Vec<MusicVideoItem>> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_discover()
            .list_online_music_videos(ListOnlineMusicVideosRequest {
                plugin_id: Some(plugin_id.to_owned()),
                artist_id: Some(artist_id.to_owned()),
                title: Some(title.to_owned()),
                artist: Some(artist.to_owned()),
                browse_kind: Some(browse_kind.to_owned()),
                limit: Some(limit.max(1)),
                language: Some(language.to_owned()),
                ..Default::default()
            })
            .await?
            .into_owned();
        Ok(resp.videos.iter().map(MusicVideoItem::from_proto).collect())
    }

    /// Resolves a Music Video into a playable stream or local item.
    /// Pass `prefer_audio_only = true` for CarPlay / Android Auto safety fallback.
    #[allow(clippy::too_many_arguments)]
    pub async fn resolve_online_music_video(
        &self,
        server_id: &str,
        plugin_id: &str,
        mv_id: &str,
        track_id: &str,
        local_track_id: &str,
        title: &str,
        artist: &str,
        max_height: i32,
        prefer_audio_only: bool,
    ) -> Result<ResolvedMusicVideo> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_discover()
            .resolve_online_music_video(ResolveOnlineMusicVideoRequest {
                plugin_id: Some(plugin_id.to_owned()),
                mv_id: Some(mv_id.to_owned()),
                track_id: Some(track_id.to_owned()),
                local_track_id: Some(local_track_id.to_owned()),
                title: Some(title.to_owned()),
                artist: Some(artist.to_owned()),
                max_height: Some(max_height.max(0)),
                prefer_audio_only: Some(prefer_audio_only),
                ..Default::default()
            })
            .await?
            .into_owned();
        Ok(ResolvedMusicVideo {
            local_item_id: resp.local_item_id.unwrap_or_default(),
            stream_path: resp.stream_path.unwrap_or_default(),
            stream_kind: resp.stream_kind.unwrap_or_default(),
            content_type: resp.content_type.unwrap_or_default(),
            height: resp.height.unwrap_or(0),
            resolution_label: resp.resolution_label.unwrap_or_default(),
            duration_ms: resp.duration_ms.unwrap_or(0),
            source_name: resp.source_name.unwrap_or_default(),
            audio_stream_path: resp.audio_stream_path.unwrap_or_default(),
            qualities: resp
                .qualities
                .iter()
                .map(|q| MusicVideoQualityOption {
                    height: q.height.unwrap_or(0),
                    label: q.label.clone().unwrap_or_default(),
                    codec: q.codec.clone().unwrap_or_default(),
                    bitrate_kbps: q.bitrate_kbps.unwrap_or(0),
                })
                .collect(),
        })
    }

    /// Persists a pinned canonical track <-> streaming platform source binding.
    #[allow(clippy::too_many_arguments)]
    pub async fn bind_track_source(
        &self,
        server_id: &str,
        item_id: &str,
        plugin_id: &str,
        external_id_key: &str,
        external_id: &str,
        title: &str,
        artist: &str,
        duration_ms: i64,
        pinned: bool,
    ) -> Result<()> {
        let conn = self.servers().connection(server_id)?;
        conn.music_discover()
            .bind_track_source(BindTrackSourceRequest {
                item_id: Some(item_id.to_owned()),
                plugin_id: Some(plugin_id.to_owned()),
                external_id_key: Some(external_id_key.to_owned()),
                external_id: Some(external_id.to_owned()),
                title: Some(title.to_owned()),
                artist: Some(artist.to_owned()),
                duration_ms: Some(duration_ms),
                pinned: Some(pinned),
                ..Default::default()
            })
            .await?;
        Ok(())
    }

    /// Creates a collaborative Music Jam room on `server_id`.
    pub async fn create_jam_session(&self, server_id: &str, name: &str) -> Result<JamRoom> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_jam()
            .create_jam_session(CreateJamSessionRequest {
                name: Some(name.to_owned()),
                ..Default::default()
            })
            .await?
            .into_owned();
        let sess = resp
            .session
            .as_option()
            .ok_or_else(|| crate::error::Error::Invalid("empty jam session".into()))?;
        Ok(JamRoom::from_proto(Some(&conn), sess))
    }

    /// Joins an existing collaborative Music Jam room by code.
    pub async fn join_jam_session(&self, server_id: &str, code: &str) -> Result<JamRoom> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_jam()
            .join_jam_session(JoinJamSessionRequest {
                code: Some(code.to_owned()),
                ..Default::default()
            })
            .await?
            .into_owned();
        let sess = resp
            .session
            .as_option()
            .ok_or_else(|| crate::error::Error::Invalid("empty jam session".into()))?;
        Ok(JamRoom::from_proto(Some(&conn), sess))
    }

    /// Fetches live state of a Music Jam room by code.
    pub async fn get_jam_session(&self, server_id: &str, code: &str) -> Result<JamRoom> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_jam()
            .get_jam_session(GetJamSessionRequest {
                code: Some(code.to_owned()),
                ..Default::default()
            })
            .await?
            .into_owned();
        let sess = resp
            .session
            .as_option()
            .ok_or_else(|| crate::error::Error::Invalid("empty jam session".into()))?;
        Ok(JamRoom::from_proto(Some(&conn), sess))
    }

    /// Leaves a collaborative Music Jam room.
    pub async fn leave_jam_session(&self, server_id: &str, code: &str) -> Result<()> {
        let conn = self.servers().connection(server_id)?;
        conn.music_jam()
            .leave_jam_session(LeaveJamSessionRequest {
                code: Some(code.to_owned()),
                ..Default::default()
            })
            .await?;
        Ok(())
    }

    /// Broadcasts playback index/playing/position updates to a Music Jam room.
    pub async fn update_jam_playback(
        &self,
        server_id: &str,
        code: &str,
        current_index: i32,
        playing: bool,
        position_ms: i64,
    ) -> Result<JamRoom> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_jam()
            .update_jam_playback(UpdateJamPlaybackRequest {
                code: Some(code.to_owned()),
                current_index: Some(current_index),
                playing: Some(playing),
                position_ms: Some(position_ms.max(0)),
                ..Default::default()
            })
            .await?
            .into_owned();
        let sess = resp
            .session
            .as_option()
            .ok_or_else(|| crate::error::Error::Invalid("empty jam session".into()))?;
        Ok(JamRoom::from_proto(Some(&conn), sess))
    }

    /// Appends a local or online track to a collaborative Music Jam room queue.
    pub async fn add_jam_queue_track(
        &self,
        server_id: &str,
        code: &str,
        entry: &MusicQueueEntry,
    ) -> Result<JamRoom> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_jam()
            .add_jam_queue_track(AddJamQueueTrackRequest {
                code: Some(code.to_owned()),
                entry: entry.to_mixed_input().into(),
                ..Default::default()
            })
            .await?
            .into_owned();
        let sess = resp
            .session
            .as_option()
            .ok_or_else(|| crate::error::Error::Invalid("empty jam session".into()))?;
        Ok(JamRoom::from_proto(Some(&conn), sess))
    }

    /// Removes a track entry from a collaborative Music Jam room queue.
    pub async fn remove_jam_queue_track(
        &self,
        server_id: &str,
        code: &str,
        entry_id: &str,
    ) -> Result<JamRoom> {
        let conn = self.servers().connection(server_id)?;
        let resp = conn
            .music_jam()
            .remove_jam_queue_track(RemoveJamQueueTrackRequest {
                code: Some(code.to_owned()),
                entry_id: Some(entry_id.to_owned()),
                ..Default::default()
            })
            .await?
            .into_owned();
        let sess = resp
            .session
            .as_option()
            .ok_or_else(|| crate::error::Error::Invalid("empty jam session".into()))?;
        Ok(JamRoom::from_proto(Some(&conn), sess))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn track(id: &str, unavailable: bool) -> MusicQueueEntry {
        MusicQueueEntry {
            item_id: id.to_owned(),
            title: format!("Track {id}"),
            unavailable,
            ..Default::default()
        }
    }

    #[test]
    fn mixed_queue_transitions_and_precache_window() {
        let mut q = MusicQueueState::default();
        q.set_queue(
            vec![
                track("a", false),
                track("b", true), // unavailable -> auto-skipped
                track("c", false),
                track("d", false),
                track("e", false),
            ],
            0,
        );
        // Precache skips unavailable track "b" and cached track "c".
        let cached = HashSet::from(["local:c".to_owned()]);
        let win = q.precache_window(2, &cached);
        assert_eq!(
            win.iter().map(|t| t.item_id.as_str()).collect::<Vec<_>>(),
            vec!["d", "e"]
        );

        // Advancing from "a" skips unavailable "b" and lands on "c".
        assert_eq!(q.advance(true).unwrap().item_id, "c");

        // Repeat One stays on "c" on natural end, moves to "d" on manual skip.
        q.repeat = MusicRepeatMode::One;
        assert_eq!(q.advance(true).unwrap().item_id, "c");
        assert_eq!(q.advance(false).unwrap().item_id, "d");

        // Reorder and remove keep current_index tracking "d".
        q.move_item(3, 0);
        assert_eq!(q.current().unwrap().item_id, "d");
        q.remove_at(1);
        assert_eq!(q.current().unwrap().item_id, "d");
    }

    #[test]
    fn shuffle_skips_unavailable_and_rewinds_history() {
        let mut q = MusicQueueState::default();
        q.set_queue(
            vec![
                track("a", false),
                track("dead1", true),
                track("dead2", true),
                track("b", false),
                track("c", false),
            ],
            0,
        );
        q.shuffle = true;
        let first = q.advance(true).unwrap().item_id.clone();
        assert!(
            first == "b" || first == "c",
            "shuffle picked unavailable {first}"
        );
        let second = q.advance(true).unwrap().item_id.clone();
        assert!(
            second != first && (second == "b" || second == "c"),
            "shuffle picked {second} after {first}"
        );
        // Rewinding in shuffle mode returns through exact shuffle history.
        assert_eq!(q.previous(0).unwrap().item_id, first);
        assert_eq!(q.previous(0).unwrap().item_id, "a");
    }

    #[test]
    fn jam_room_preserves_entry_id_and_hydrates_local_item() {
        use mavio_api::proto::mavio::library::v1::Item;
        use mavio_api::proto::mavio::music::v1::JamQueueEntry;

        let sess = JamSession {
            code: Some("ABC123".into()),
            name: Some("Living Room".into()),
            queue: vec![
                JamQueueEntry {
                    id: Some("entry-local-1".into()),
                    item_id: Some("item-uuid-1".into()),
                    item: Item {
                        id: Some("item-uuid-1".into()),
                        name: Some("Qing Tian".into()),
                        artists: vec!["Jay Chou".into()],
                        album_name: Some("Ye Hui Mei".into()),
                        runtime: ProtoDuration {
                            seconds: 269,
                            nanos: 0,
                            ..Default::default()
                        }
                        .into(),
                        ..Default::default()
                    }
                    .into(),
                    ..Default::default()
                },
                JamQueueEntry {
                    id: Some("entry-online-2".into()),
                    online_track: OnlineMusicTrack {
                        plugin_id: Some("dev.mavio.music-qq".into()),
                        external_id: Some("qq-1".into()),
                        title: Some("Nightcall".into()),
                        artist: Some("Kavinsky".into()),
                        ..Default::default()
                    }
                    .into(),
                    ..Default::default()
                },
            ],
            ..Default::default()
        };
        let room = JamRoom::from_proto(None, &sess);
        assert_eq!(room.queue.len(), 2);
        assert_eq!(room.queue[0].entry_id, "entry-local-1");
        assert_eq!(room.queue[0].item_id, "item-uuid-1");
        assert_eq!(room.queue[0].title, "Qing Tian");
        assert_eq!(room.queue[0].artist, "Jay Chou");
        assert_eq!(room.queue[0].album, "Ye Hui Mei");
        assert_eq!(room.queue[0].duration_ms, 269_000);
        assert_eq!(room.queue[1].entry_id, "entry-online-2");
        assert_eq!(room.queue[1].title, "Nightcall");
    }
}
