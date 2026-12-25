use lofty::config::{ParseOptions, ParsingMode, WriteOptions};
use lofty::file::{AudioFile, FileType, TaggedFile, TaggedFileExt};
use lofty::picture::{Picture, PictureType};
use lofty::probe::Probe;
use lofty::tag::{Accessor, ItemKey, ItemValue, Tag, TagExt, TagItem};
use serde::{Deserialize, Serialize};
use std::io::Cursor;

#[derive(Debug, Default, Serialize, Deserialize)]
pub struct AudioTags {
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub title: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub artist: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub artists: Vec<String>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub album: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub album_artist: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub album_artists: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub composers: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub genres: Vec<String>,
    #[serde(default, skip_serializing_if = "is_zero_u32")]
    pub track_number: u32,
    #[serde(default, skip_serializing_if = "is_zero_u32")]
    pub track_total: u32,
    #[serde(default, skip_serializing_if = "is_zero_u32")]
    pub disc_number: u32,
    #[serde(default, skip_serializing_if = "is_zero_u32")]
    pub disc_total: u32,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub disc_subtitle: String,
    #[serde(default, skip_serializing_if = "is_zero_u32")]
    pub year: u32,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub date: String,
    #[serde(default, skip_serializing_if = "is_zero_u32")]
    pub original_year: u32,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub isrc: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub catalog_number: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub label: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub barcode: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub release_type: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub musicbrainz_track_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub musicbrainz_recording_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub musicbrainz_album_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub musicbrainz_artist_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub musicbrainz_album_artist_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub musicbrainz_release_group_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub acoustid_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub acoustid_fingerprint: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub replaygain_track_gain: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub replaygain_track_peak: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub replaygain_album_gain: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub replaygain_album_peak: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub bpm: Option<f64>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub initial_key: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub lyrics: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub comment: String,
    #[serde(default)]
    pub has_picture: bool,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub picture_mime: String,
    #[serde(default, skip_serializing_if = "is_zero_u64")]
    pub duration_ms: u64,
    #[serde(default, skip_serializing_if = "is_zero_u32")]
    pub sample_rate: u32,
    #[serde(default, skip_serializing_if = "is_zero_u8")]
    pub bit_depth: u8,
    #[serde(default, skip_serializing_if = "is_zero_u8")]
    pub channels: u8,
    #[serde(default, skip_serializing_if = "is_zero_u32")]
    pub bitrate_kbps: u32,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub file_type: String,
}

fn is_zero_u32(v: &u32) -> bool {
    *v == 0
}
fn is_zero_u64(v: &u64) -> bool {
    *v == 0
}
fn is_zero_u8(v: &u8) -> bool {
    *v == 0
}

#[derive(Debug, Default, Deserialize)]
pub struct AudioTagPatch {
    pub title: Option<String>,
    pub artist: Option<String>,
    pub album: Option<String>,
    pub album_artist: Option<String>,
    pub genre: Option<String>,
    pub track_number: Option<u32>,
    pub track_total: Option<u32>,
    pub disc_number: Option<u32>,
    pub disc_total: Option<u32>,
    pub disc_subtitle: Option<String>,
    pub year: Option<u32>,
    pub isrc: Option<String>,
    pub catalog_number: Option<String>,
    pub label: Option<String>,
    pub barcode: Option<String>,
    pub release_type: Option<String>,
    pub musicbrainz_track_id: Option<String>,
    pub musicbrainz_recording_id: Option<String>,
    pub musicbrainz_album_id: Option<String>,
    pub musicbrainz_artist_id: Option<String>,
    pub musicbrainz_album_artist_id: Option<String>,
    pub musicbrainz_release_group_id: Option<String>,
    pub lyrics: Option<String>,
    pub comment: Option<String>,
}

fn file_type_from_ext(ext: &str) -> Option<FileType> {
    let e = ext.trim().trim_start_matches('.').to_ascii_lowercase();
    match e.as_str() {
        "flac" => Some(FileType::Flac),
        "mp3" => Some(FileType::Mpeg),
        "m4a" | "mp4" | "aac" | "alac" => Some(FileType::Mp4),
        "opus" => Some(FileType::Opus),
        "ogg" | "oga" => Some(FileType::Vorbis),
        "wv" => Some(FileType::WavPack),
        "ape" => Some(FileType::Ape),
        "wav" => Some(FileType::Wav),
        "aiff" | "aif" => Some(FileType::Aiff),
        "mpc" => Some(FileType::Mpc),
        _ => None,
    }
}

fn file_type_name(ft: FileType) -> &'static str {
    match ft {
        FileType::Flac => "flac",
        FileType::Mpeg => "mp3",
        FileType::Mp4 => "mp4",
        FileType::Opus => "opus",
        FileType::Vorbis => "vorbis",
        FileType::WavPack => "wavpack",
        FileType::Ape => "ape",
        FileType::Wav => "wav",
        FileType::Aiff => "aiff",
        FileType::Mpc => "mpc",
        FileType::Speex => "speex",
        _ => "other",
    }
}

fn probe_bytes(data: &[u8], ext: &str, read_properties: bool) -> Result<TaggedFile, String> {
    let opts = ParseOptions::new()
        .parsing_mode(ParsingMode::Relaxed)
        .read_properties(read_properties);
    let cursor = Cursor::new(data);
    let probe = Probe::new(cursor).options(opts);
    let probe = if let Some(ft) = file_type_from_ext(ext) {
        probe.set_file_type(ft)
    } else {
        probe.guess_file_type().map_err(|e| e.to_string())?
    };
    probe.read().map_err(|e| e.to_string())
}

fn parse_rg_db(s: &str) -> Option<f64> {
    let trimmed = s
        .trim()
        .trim_end_matches("dB")
        .trim_end_matches("db")
        .trim();
    trimmed.parse::<f64>().ok()
}

fn parse_f64_str(s: &str) -> Option<f64> {
    s.trim().parse::<f64>().ok()
}

fn collect_strings(tag: &Tag, key: ItemKey) -> Vec<String> {
    let mut out = Vec::new();
    for item in tag.get_items(key) {
        if let Some(s) = item.value().text() {
            let trimmed = s.trim();
            if !trimmed.is_empty() && !out.iter().any(|x| x == trimmed) {
                out.push(trimmed.to_string());
            }
        }
    }
    out
}

fn first_string(tag: &Tag, key: ItemKey) -> String {
    tag.get_string(key)
        .map(|s| s.trim().to_string())
        .unwrap_or_default()
}

fn select_cover(pictures: &[Picture]) -> Option<&Picture> {
    pictures
        .iter()
        .find(|p| p.pic_type() == PictureType::CoverFront)
        .or_else(|| pictures.first())
}

pub fn read_tags(data: &[u8], ext: &str) -> Result<AudioTags, String> {
    let tagged = probe_bytes(data, ext, true).or_else(|_| probe_bytes(data, ext, false))?;

    let mut out = AudioTags {
        file_type: file_type_name(tagged.file_type()).to_string(),
        ..AudioTags::default()
    };

    let props = tagged.properties();
    out.duration_ms = props.duration().as_millis() as u64;
    out.sample_rate = props.sample_rate().unwrap_or(0);
    out.bit_depth = props.bit_depth().unwrap_or(0);
    out.channels = props.channels().unwrap_or(0);
    out.bitrate_kbps = props.audio_bitrate().unwrap_or(0);

    let mut tags_ordered: Vec<&Tag> = Vec::new();
    if let Some(primary) = tagged.primary_tag() {
        tags_ordered.push(primary);
    }
    for t in tagged.tags() {
        if !tags_ordered
            .iter()
            .any(|existing| std::ptr::eq(*existing, t))
        {
            tags_ordered.push(t);
        }
    }

    for tag in tags_ordered {
        if out.title.is_empty()
            && let Some(v) = tag.title()
        {
            out.title = v.trim().to_string();
        }
        if out.artist.is_empty()
            && let Some(v) = tag.artist()
        {
            out.artist = v.trim().to_string();
        }
        if out.artists.is_empty() {
            out.artists = collect_strings(tag, ItemKey::TrackArtist);
        }
        if out.album.is_empty()
            && let Some(v) = tag.album()
        {
            out.album = v.trim().to_string();
        }
        if out.album_artist.is_empty() {
            out.album_artist = first_string(tag, ItemKey::AlbumArtist);
        }
        if out.album_artists.is_empty() {
            out.album_artists = collect_strings(tag, ItemKey::AlbumArtist);
        }
        if out.composers.is_empty() {
            out.composers = collect_strings(tag, ItemKey::Composer);
        }
        if out.genres.is_empty() {
            out.genres = collect_strings(tag, ItemKey::Genre);
        }
        if out.track_number == 0 {
            out.track_number = tag.track().unwrap_or(0);
        }
        if out.track_total == 0 {
            out.track_total = tag.track_total().unwrap_or(0);
        }
        if out.disc_number == 0 {
            out.disc_number = tag.disk().unwrap_or(0);
        }
        if out.disc_total == 0 {
            out.disc_total = tag.disk_total().unwrap_or(0);
        }
        if out.disc_subtitle.is_empty() {
            out.disc_subtitle = first_string(tag, ItemKey::SetSubtitle);
        }
        if out.date.is_empty() {
            out.date = first_string(tag, ItemKey::RecordingDate);
            if out.date.is_empty() {
                out.date = first_string(tag, ItemKey::Year);
            }
        }
        if out.year == 0 {
            if let Some(ts) = tag.date() {
                out.year = u32::from(ts.year);
            } else if out.date.len() >= 4
                && let Ok(y) = out.date[..4].parse::<u32>()
            {
                out.year = y;
            }
        }
        if out.original_year == 0 {
            let orig = first_string(tag, ItemKey::OriginalReleaseDate);
            if orig.len() >= 4
                && let Ok(y) = orig[..4].parse::<u32>()
            {
                out.original_year = y;
            }
        }
        if out.isrc.is_empty() {
            out.isrc = first_string(tag, ItemKey::Isrc);
        }
        if out.catalog_number.is_empty() {
            out.catalog_number = first_string(tag, ItemKey::CatalogNumber);
        }
        if out.label.is_empty() {
            out.label = first_string(tag, ItemKey::Label);
            if out.label.is_empty() {
                out.label = first_string(tag, ItemKey::Publisher);
            }
        }
        if out.barcode.is_empty() {
            out.barcode = first_string(tag, ItemKey::Barcode);
        }
        if out.release_type.is_empty() {
            out.release_type = first_string(tag, ItemKey::MusicBrainzReleaseType);
        }
        if out.musicbrainz_track_id.is_empty() {
            out.musicbrainz_track_id = first_string(tag, ItemKey::MusicBrainzTrackId);
        }
        if out.musicbrainz_recording_id.is_empty() {
            out.musicbrainz_recording_id = first_string(tag, ItemKey::MusicBrainzRecordingId);
        }
        if out.musicbrainz_album_id.is_empty() {
            out.musicbrainz_album_id = first_string(tag, ItemKey::MusicBrainzReleaseId);
        }
        if out.musicbrainz_artist_id.is_empty() {
            out.musicbrainz_artist_id = first_string(tag, ItemKey::MusicBrainzArtistId);
        }
        if out.musicbrainz_album_artist_id.is_empty() {
            out.musicbrainz_album_artist_id =
                first_string(tag, ItemKey::MusicBrainzReleaseArtistId);
        }
        if out.musicbrainz_release_group_id.is_empty() {
            out.musicbrainz_release_group_id =
                first_string(tag, ItemKey::MusicBrainzReleaseGroupId);
        }
        if out.acoustid_id.is_empty() {
            out.acoustid_id = first_string(tag, ItemKey::AcoustId);
        }
        if out.acoustid_fingerprint.is_empty() {
            out.acoustid_fingerprint = first_string(tag, ItemKey::AcoustIdFingerprint);
        }
        if out.replaygain_track_gain.is_none() {
            let s = first_string(tag, ItemKey::ReplayGainTrackGain);
            if !s.is_empty() {
                out.replaygain_track_gain = parse_rg_db(&s);
            }
        }
        if out.replaygain_track_peak.is_none() {
            let s = first_string(tag, ItemKey::ReplayGainTrackPeak);
            if !s.is_empty() {
                out.replaygain_track_peak = parse_f64_str(&s);
            }
        }
        if out.replaygain_album_gain.is_none() {
            let s = first_string(tag, ItemKey::ReplayGainAlbumGain);
            if !s.is_empty() {
                out.replaygain_album_gain = parse_rg_db(&s);
            }
        }
        if out.replaygain_album_peak.is_none() {
            let s = first_string(tag, ItemKey::ReplayGainAlbumPeak);
            if !s.is_empty() {
                out.replaygain_album_peak = parse_f64_str(&s);
            }
        }
        if out.bpm.is_none() {
            let s = first_string(tag, ItemKey::Bpm);
            if !s.is_empty() {
                out.bpm = parse_f64_str(&s);
            }
        }
        if out.initial_key.is_empty() {
            out.initial_key = first_string(tag, ItemKey::InitialKey);
        }
        if out.lyrics.is_empty() {
            out.lyrics = first_string(tag, ItemKey::Lyrics);
        }
        if out.comment.is_empty()
            && let Some(v) = tag.comment()
        {
            out.comment = v.trim().to_string();
        }
        if !out.has_picture
            && let Some(pic) = select_cover(tag.pictures())
        {
            out.has_picture = true;
            out.picture_mime = pic
                .mime_type()
                .map(|m| m.as_str().to_string())
                .unwrap_or_default();
        }
    }

    Ok(out)
}

pub fn extract_picture(data: &[u8], ext: &str) -> Result<Option<(Vec<u8>, String)>, String> {
    let tagged = probe_bytes(data, ext, false)?;
    if let Some(primary) = tagged.primary_tag()
        && let Some(pic) = select_cover(primary.pictures())
    {
        let mime = pic
            .mime_type()
            .map(|m| m.as_str().to_string())
            .unwrap_or_default();
        return Ok(Some((pic.data().to_vec(), mime)));
    }
    for t in tagged.tags() {
        if let Some(pic) = select_cover(t.pictures()) {
            let mime = pic
                .mime_type()
                .map(|m| m.as_str().to_string())
                .unwrap_or_default();
            return Ok(Some((pic.data().to_vec(), mime)));
        }
    }
    Ok(None)
}

fn set_or_remove_text(tag: &mut Tag, key: ItemKey, val: Option<String>) {
    if let Some(v) = val {
        let trimmed = v.trim();
        if trimmed.is_empty() {
            tag.remove_key(key);
        } else {
            tag.insert(TagItem::new(key, ItemValue::Text(trimmed.to_string())));
        }
    }
}

pub fn write_tags(data: &[u8], ext: &str, patch: AudioTagPatch) -> Result<Vec<u8>, String> {
    let mut tagged = probe_bytes(data, ext, false)?;
    let primary_type = tagged.primary_tag_type();
    if tagged.primary_tag().is_none() {
        tagged.insert_tag(Tag::new(primary_type));
    }
    let tag = tagged
        .primary_tag_mut()
        .ok_or_else(|| "no writable primary tag".to_string())?;

    if let Some(v) = patch.title {
        if v.trim().is_empty() {
            tag.remove_title();
        } else {
            tag.set_title(v.trim().to_string());
        }
    }
    if let Some(v) = patch.artist {
        if v.trim().is_empty() {
            tag.remove_artist();
        } else {
            tag.set_artist(v.trim().to_string());
        }
    }
    if let Some(v) = patch.album {
        if v.trim().is_empty() {
            tag.remove_album();
        } else {
            tag.set_album(v.trim().to_string());
        }
    }
    set_or_remove_text(tag, ItemKey::AlbumArtist, patch.album_artist);
    if let Some(v) = patch.genre {
        if v.trim().is_empty() {
            tag.remove_genre();
        } else {
            tag.set_genre(v.trim().to_string());
        }
    }
    if let Some(v) = patch.track_number {
        if v == 0 {
            tag.remove_track();
        } else {
            tag.set_track(v);
        }
    }
    if let Some(v) = patch.track_total {
        if v == 0 {
            tag.remove_track_total();
        } else {
            tag.set_track_total(v);
        }
    }
    if let Some(v) = patch.disc_number {
        if v == 0 {
            tag.remove_disk();
        } else {
            tag.set_disk(v);
        }
    }
    if let Some(v) = patch.disc_total {
        if v == 0 {
            tag.remove_disk_total();
        } else {
            tag.set_disk_total(v);
        }
    }
    set_or_remove_text(tag, ItemKey::SetSubtitle, patch.disc_subtitle);
    if let Some(v) = patch.year {
        if v == 0 {
            tag.remove_date();
            tag.remove_key(ItemKey::Year);
        } else {
            set_or_remove_text(tag, ItemKey::RecordingDate, Some(v.to_string()));
        }
    }
    set_or_remove_text(tag, ItemKey::Isrc, patch.isrc);
    set_or_remove_text(tag, ItemKey::CatalogNumber, patch.catalog_number);
    set_or_remove_text(tag, ItemKey::Label, patch.label);
    set_or_remove_text(tag, ItemKey::Barcode, patch.barcode);
    set_or_remove_text(tag, ItemKey::MusicBrainzReleaseType, patch.release_type);
    set_or_remove_text(tag, ItemKey::MusicBrainzTrackId, patch.musicbrainz_track_id);
    set_or_remove_text(
        tag,
        ItemKey::MusicBrainzRecordingId,
        patch.musicbrainz_recording_id,
    );
    set_or_remove_text(
        tag,
        ItemKey::MusicBrainzReleaseId,
        patch.musicbrainz_album_id,
    );
    set_or_remove_text(
        tag,
        ItemKey::MusicBrainzArtistId,
        patch.musicbrainz_artist_id,
    );
    set_or_remove_text(
        tag,
        ItemKey::MusicBrainzReleaseArtistId,
        patch.musicbrainz_album_artist_id,
    );
    set_or_remove_text(
        tag,
        ItemKey::MusicBrainzReleaseGroupId,
        patch.musicbrainz_release_group_id,
    );
    set_or_remove_text(tag, ItemKey::Lyrics, patch.lyrics);
    if let Some(v) = patch.comment {
        if v.trim().is_empty() {
            tag.remove_comment();
        } else {
            tag.set_comment(v.trim().to_string());
        }
    }

    let mut out_buf = data.to_vec();
    let mut cursor = Cursor::new(&mut out_buf);
    tag.save_to(&mut cursor, WriteOptions::default())
        .map_err(|e| e.to_string())?;
    Ok(out_buf)
}

// ============================================================================
// WebAssembly C ABI
// ============================================================================

#[unsafe(no_mangle)]
pub extern "C" fn tag_alloc(size: usize) -> *mut u8 {
    let mut v = Vec::<u8>::with_capacity(size.max(1));
    let ptr = v.as_mut_ptr();
    std::mem::forget(v);
    ptr
}

/// Frees a buffer previously returned by `tag_alloc` or an output pointer.
///
/// # Safety
/// `ptr` must have been allocated by `tag_alloc` or leaked with matching `size`.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn tag_dealloc(ptr: *mut u8, size: usize) {
    if ptr.is_null() {
        return;
    }
    unsafe {
        let _ = Vec::from_raw_parts(ptr, 0, size.max(1));
    }
}

fn leak_vec(mut v: Vec<u8>) -> (u32, u32) {
    v.shrink_to_fit();
    let ptr = v.as_mut_ptr() as u32;
    let len = v.len() as u32;
    std::mem::forget(v);
    (ptr, len)
}

/// Reads audio tags from `buf_ptr[..buf_len]` and writes the JSON result pointer/length.
///
/// # Safety
/// All non-null pointers must be valid for the requested byte lengths.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn tag_read(
    buf_ptr: *const u8,
    buf_len: usize,
    ext_ptr: *const u8,
    ext_len: usize,
    out_ptr_ptr: *mut u32,
    out_len_ptr: *mut u32,
) -> i32 {
    if buf_ptr.is_null() || out_ptr_ptr.is_null() || out_len_ptr.is_null() {
        return -1;
    }
    let data = unsafe { std::slice::from_raw_parts(buf_ptr, buf_len) };
    let ext = if ext_ptr.is_null() || ext_len == 0 {
        ""
    } else {
        std::str::from_utf8(unsafe { std::slice::from_raw_parts(ext_ptr, ext_len) }).unwrap_or("")
    };

    match read_tags(data, ext) {
        Ok(tags) => match serde_json::to_vec(&tags) {
            Ok(bytes) => {
                let (p, l) = leak_vec(bytes);
                unsafe {
                    *out_ptr_ptr = p;
                    *out_len_ptr = l;
                }
                0
            }
            Err(_) => -3,
        },
        Err(_) => -2,
    }
}

/// Extracts embedded front cover art and MIME type from `buf_ptr[..buf_len]`.
///
/// # Safety
/// All non-null pointers must be valid for the requested byte lengths.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn tag_extract_picture(
    buf_ptr: *const u8,
    buf_len: usize,
    ext_ptr: *const u8,
    ext_len: usize,
    out_ptr_ptr: *mut u32,
    out_len_ptr: *mut u32,
    mime_ptr_ptr: *mut u32,
    mime_len_ptr: *mut u32,
) -> i32 {
    if buf_ptr.is_null()
        || out_ptr_ptr.is_null()
        || out_len_ptr.is_null()
        || mime_ptr_ptr.is_null()
        || mime_len_ptr.is_null()
    {
        return -1;
    }
    let data = unsafe { std::slice::from_raw_parts(buf_ptr, buf_len) };
    let ext = if ext_ptr.is_null() || ext_len == 0 {
        ""
    } else {
        std::str::from_utf8(unsafe { std::slice::from_raw_parts(ext_ptr, ext_len) }).unwrap_or("")
    };
    match extract_picture(data, ext) {
        Ok(Some((bytes, mime))) => {
            let (p, l) = leak_vec(bytes);
            let (mp, ml) = leak_vec(mime.into_bytes());
            unsafe {
                *out_ptr_ptr = p;
                *out_len_ptr = l;
                *mime_ptr_ptr = mp;
                *mime_len_ptr = ml;
            }
            1
        }
        Ok(None) => 0,
        Err(_) => -2,
    }
}

/// Applies a JSON `AudioTagPatch` to `buf_ptr[..buf_len]` and returns the rewritten bytes.
///
/// # Safety
/// All non-null pointers must be valid for the requested byte lengths.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn tag_write(
    buf_ptr: *const u8,
    buf_len: usize,
    ext_ptr: *const u8,
    ext_len: usize,
    patch_ptr: *const u8,
    patch_len: usize,
    out_ptr_ptr: *mut u32,
    out_len_ptr: *mut u32,
) -> i32 {
    if buf_ptr.is_null() || patch_ptr.is_null() || out_ptr_ptr.is_null() || out_len_ptr.is_null() {
        return -1;
    }
    let data = unsafe { std::slice::from_raw_parts(buf_ptr, buf_len) };
    let ext = if ext_ptr.is_null() || ext_len == 0 {
        ""
    } else {
        std::str::from_utf8(unsafe { std::slice::from_raw_parts(ext_ptr, ext_len) }).unwrap_or("")
    };
    let patch_bytes = unsafe { std::slice::from_raw_parts(patch_ptr, patch_len) };
    let patch: AudioTagPatch = match serde_json::from_slice(patch_bytes) {
        Ok(p) => p,
        Err(_) => return -2,
    };
    match write_tags(data, ext, patch) {
        Ok(out) => {
            let (p, l) = leak_vec(out);
            unsafe {
                *out_ptr_ptr = p;
                *out_len_ptr = l;
            }
            0
        }
        Err(_) => -3,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Build a minimal valid FLAC byte stream (fLaC magic + STREAMINFO + PADDING).
    fn minimal_flac() -> Vec<u8> {
        let mut out = Vec::new();
        out.extend_from_slice(b"fLaC");
        // Block 0: is_last=0 | type=0 (STREAMINFO), length=34 (0x000022)
        out.extend_from_slice(&[0x00, 0x00, 0x00, 0x22]);
        let mut si = [0u8; 34];
        si[0] = 0x10;
        si[2] = 0x10;
        si[10] = 0x0A;
        si[11] = 0xC4;
        si[12] = 0x42;
        si[13] = 0xF0;
        si[17] = 44;
        out.extend_from_slice(&si);
        // Block 1: is_last=1 (0x80) | type=1 (PADDING), length=16
        out.extend_from_slice(&[0x81, 0x00, 0x00, 0x10]);
        out.extend_from_slice(&[0u8; 16]);
        out
    }

    #[test]
    fn roundtrip_flac_tags() {
        let flac = minimal_flac();
        let patch = AudioTagPatch {
            title: Some("晴天".to_string()),
            artist: Some("周杰伦".to_string()),
            album: Some("叶惠美".to_string()),
            album_artist: Some("周杰伦".to_string()),
            track_number: Some(3),
            track_total: Some(11),
            disc_number: Some(1),
            year: Some(2003),
            isrc: Some("TWK970300403".to_string()),
            musicbrainz_recording_id: Some("11111111-2222-3333-4444-555555555555".to_string()),
            ..AudioTagPatch::default()
        };
        let written = write_tags(&flac, "flac", patch).expect("write_tags");
        let tags = read_tags(&written, "flac").expect("read_tags");
        assert_eq!(tags.title, "晴天");
        assert_eq!(tags.artist, "周杰伦");
        assert_eq!(tags.album, "叶惠美");
        assert_eq!(tags.album_artist, "周杰伦");
        assert_eq!(tags.track_number, 3);
        assert_eq!(tags.track_total, 11);
        assert_eq!(tags.year, 2003);
        assert_eq!(tags.isrc, "TWK970300403");
        assert_eq!(
            tags.musicbrainz_recording_id,
            "11111111-2222-3333-4444-555555555555"
        );
        assert_eq!(tags.sample_rate, 44100);
        assert_eq!(tags.bit_depth, 16);
        assert_eq!(tags.channels, 2);
        assert_eq!(tags.file_type, "flac");
    }
}
