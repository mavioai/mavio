//! The Swift and Kotlin API of the shared core, exported with UniFFI
//! (`docs/clients.md` §5.3). The `uniffi-bindgen` crate generates their
//! sources from the built library.
//!
//! The core runs on one Tokio runtime of the process; the async functions
//! run their work there and cancel it when the app drops their future.

mod caps;
mod types;

use std::collections::HashMap;
use std::fmt;
use std::future::Future;
use std::sync::{Arc, Mutex, OnceLock};
use std::time::{Duration, SystemTime};

use buffa::Message;
use mavio_api::proto::mavio::library::v1::ScanPhase;
use mavio_api::proto::mavio::playback::v1::{PlayMethod, SubtitleMethod};
use mavio_api::proto::mavio::session::v1::__buffa::oneof::event::Kind;
use mavio_api::proto::mavio::session::v1::Event;
use mavio_core::{
    Account, AccountSecurity, Core, Details, DeviceInfo, DeviceSession, DownloadEntry, Filter,
    FoundServer, Libraries, LinkRequest, Page, PersonDetails, PlaybackOptions, PlaybackPreferences,
    RemoteCommand, Row, SearchResults, ServerInfo, ServerRecord, SignInState, Sort, Store,
    StreamState, SwitchableUser, TotpSetup, Transfer,
};
use tokio::runtime::Runtime;

pub use caps::*;

// Links libdovi, whose C API the library exports.
#[cfg(feature = "dovi")]
use dolby_vision as _;

uniffi::setup_scaffolding!();

/// The subtitle appearance of a kind of device the user chose none for.
#[uniffi::export]
pub fn default_subtitle_appearance(kind: mavio_core::DeviceKind) -> mavio_core::SubtitleAppearance {
    mavio_core::SubtitleAppearance::default_for(kind)
}

/// How subtitles look on a kind of the user's devices: the preferences'
/// look for it, else its default.
#[uniffi::export]
pub fn playback_subtitle_appearance(
    preferences: mavio_core::PlaybackPreferences,
    kind: mavio_core::DeviceKind,
) -> mavio_core::DeviceSubtitleAppearance {
    preferences.subtitle_appearance(kind)
}

/// An appearance with a preset's look, its own margin and ASS override
/// kept.
#[uniffi::export]
pub fn subtitle_appearance_with_preset(
    appearance: mavio_core::SubtitleAppearance,
    preset: mavio_core::SubtitlePreset,
) -> mavio_core::SubtitleAppearance {
    appearance.with_preset(preset)
}

/// The preset an appearance's look is, if any.
#[uniffi::export]
pub fn subtitle_appearance_preset(
    appearance: mavio_core::SubtitleAppearance,
) -> Option<mavio_core::SubtitlePreset> {
    appearance.preset()
}

/// The options of mpv that draw subtitles in an appearance, its font the
/// face named, when given.
#[uniffi::export]
pub fn subtitle_mpv_options(
    appearance: mavio_core::SubtitleAppearance,
    font: Option<String>,
) -> HashMap<String, String> {
    appearance
        .mpv_options(font.as_deref())
        .into_iter()
        .collect()
}

/// The text of a secondary subtitle showing at a time.
#[derive(Debug, Clone, uniffi::Record)]
pub struct SecondaryText {
    /// Its lines, joined with line breaks.
    pub text: String,
    /// When the soonest of its cues hides.
    pub end: Duration,
}

/// A secondary subtitle's cues, from the WebVTT of its track's `text_url`,
/// which players draw under the primary.
#[derive(uniffi::Object)]
pub struct SecondarySubtitle(mavio_core::SecondaryCues);

#[uniffi::export]
impl SecondarySubtitle {
    /// The cues of a WebVTT file.
    #[uniffi::constructor]
    pub fn new(webvtt: String) -> Arc<Self> {
        Arc::new(SecondarySubtitle(mavio_core::SecondaryCues::parse_webvtt(
            &webvtt,
        )))
    }

    /// The text showing at a time, unset when none does.
    pub fn text_at(&self, at: Duration) -> Option<SecondaryText> {
        self.0
            .text_at(at)
            .map(|(text, end)| SecondaryText { text, end })
    }

    /// An ASS script of the cues for libmpv's secondary subtitle, in an
    /// appearance's secondary size and color, its font the face named.
    pub fn mpv_ass(
        &self,
        appearance: mavio_core::SubtitleAppearance,
        font: Option<String>,
    ) -> String {
        self.0.mpv_ass(&appearance, font.as_deref())
    }

    /// The primary subtitle's `sub-margin-y` while the secondary shows
    /// under it.
    pub fn mpv_primary_margin(&self, appearance: mavio_core::SubtitleAppearance) -> f32 {
        self.0.mpv_primary_margin(&appearance)
    }
}

/// The version of the core.
#[uniffi::export]
pub fn core_version() -> String {
    mavio_core::VERSION.to_owned()
}

/// Whether a server's address is on the local network, where clients
/// send more than over the internet.
#[uniffi::export]
pub fn is_local_address(address: String) -> bool {
    mavio_core::is_local_address(&address)
}

/// Sets the languages the app is shown in, most wanted first, as BCP 47
/// tags such as `zh-Hans`: every call asks the servers for them, which
/// translate what they name in them, such as the plugins.
#[uniffi::export]
pub fn set_languages(tags: Vec<String>) {
    mavio_core::set_languages(&tags);
}

/// The runtime of the core's tasks.
fn runtime() -> &'static Runtime {
    static RUNTIME: OnceLock<Runtime> = OnceLock::new();
    RUNTIME.get_or_init(|| {
        tokio::runtime::Builder::new_multi_thread()
            .worker_threads(2)
            .thread_name("mavio-core")
            .enable_all()
            .build()
            .expect("the core's runtime starts")
    })
}

/// Aborts a task when the future awaiting it is dropped.
struct AbortOnDrop(tokio::task::AbortHandle);

impl Drop for AbortOnDrop {
    fn drop(&mut self) {
        self.0.abort();
    }
}

/// Runs work on the core's runtime, whichever executor awaits it.
async fn run<T: Send + 'static>(work: impl Future<Output = T> + Send + 'static) -> T {
    let task = runtime().spawn(work);
    let _abort = AbortOnDrop(task.abort_handle());
    match task.await {
        Ok(v) => v,
        Err(e) if e.is_panic() => std::panic::resume_unwind(e.into_panic()),
        Err(_) => unreachable!("the task is aborted only with its future"),
    }
}

/// Why a call failed.
#[derive(Debug, uniffi::Error)]
pub enum CoreError {
    /// The server did not answer; the call may be retried.
    Unreachable {
        /// What happened.
        reason: String,
    },
    /// The server does not know the user or token; they sign in again.
    Unauthenticated {
        /// What happened.
        reason: String,
    },
    /// The user may not do this.
    PermissionDenied {
        /// What happened.
        reason: String,
    },
    /// What was asked for does not exist.
    NotFound {
        /// What happened.
        reason: String,
    },
    /// The request was wrong, such as a malformed address.
    Invalid {
        /// What happened.
        reason: String,
    },
    /// The server is not in a state to do this.
    FailedPrecondition {
        /// What happened.
        reason: String,
    },
    /// The server failed.
    Server {
        /// What happened.
        reason: String,
    },
    /// The offline store failed.
    Store {
        /// What happened.
        reason: String,
    },
}

impl fmt::Display for CoreError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let (CoreError::Unreachable { reason }
        | CoreError::Unauthenticated { reason }
        | CoreError::PermissionDenied { reason }
        | CoreError::NotFound { reason }
        | CoreError::Invalid { reason }
        | CoreError::FailedPrecondition { reason }
        | CoreError::Server { reason }
        | CoreError::Store { reason }) = self;
        f.write_str(reason)
    }
}

impl std::error::Error for CoreError {}

impl From<mavio_core::Error> for CoreError {
    fn from(e: mavio_core::Error) -> Self {
        use mavio_core::Error as E;
        match e {
            E::Unreachable(reason) => CoreError::Unreachable { reason },
            E::Unauthenticated(reason) => CoreError::Unauthenticated { reason },
            E::PermissionDenied(reason) => CoreError::PermissionDenied { reason },
            E::NotFound(reason) => CoreError::NotFound { reason },
            E::Invalid(reason) => CoreError::Invalid { reason },
            E::FailedPrecondition(reason) => CoreError::FailedPrecondition { reason },
            E::Server(reason) => CoreError::Server { reason },
            E::Store(reason) => CoreError::Store { reason },
        }
    }
}

type Result<T, E = CoreError> = std::result::Result<T, E>;

/// Why switching to a member of the Mavio account's Home failed: mavio.dev
/// refused the proof, which the app answers by asking again, or anything
/// else.
#[derive(Debug, uniffi::Error)]
pub enum HomeSwitchError {
    /// The PIN was missing or wrong.
    WrongPin {
        /// What mavio.dev said.
        reason: String,
    },
    /// The member's password is needed, after too many wrong PINs.
    PasswordRequired {
        /// What mavio.dev said.
        reason: String,
    },
    /// Too many tries: the app asks to try again later.
    Wait {
        /// What mavio.dev said.
        reason: String,
    },
    /// mavio.dev did not answer; the switch may be tried again.
    Unreachable {
        /// What happened.
        reason: String,
    },
    /// Anything else.
    Failed {
        /// What happened.
        reason: String,
    },
}

impl fmt::Display for HomeSwitchError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let (HomeSwitchError::WrongPin { reason }
        | HomeSwitchError::PasswordRequired { reason }
        | HomeSwitchError::Wait { reason }
        | HomeSwitchError::Unreachable { reason }
        | HomeSwitchError::Failed { reason }) = self;
        f.write_str(reason)
    }
}

impl std::error::Error for HomeSwitchError {}

impl From<mavio_core::HomeSwitchError> for HomeSwitchError {
    fn from(e: mavio_core::HomeSwitchError) -> Self {
        use mavio_core::{HomeSwitchError as E, HomeSwitchRefusal as R};
        match e {
            E::Refused(R::Pin, reason) => HomeSwitchError::WrongPin { reason },
            E::Refused(R::Password, reason) => HomeSwitchError::PasswordRequired { reason },
            E::Refused(R::Wait, reason) => HomeSwitchError::Wait { reason },
            E::Failed(mavio_core::Error::Unreachable(reason)) => {
                HomeSwitchError::Unreachable { reason }
            }
            E::Failed(e) => HomeSwitchError::Failed {
                reason: CoreError::from(e).to_string(),
            },
        }
    }
}

/// Keeps the core's secrets in the platform's secure storage: the Keychain
/// or the Android Keystore. They are the credentials of each server's
/// session, under the server's ID, and the device key, under
/// `device-key`, kept as they are. The app implements it.
#[uniffi::export(with_foreign)]
pub trait SecureTokens: Send + Sync {
    /// What is kept under an ID, if anything.
    fn token(&self, server_id: String) -> Option<String>;
    /// Keeps a value under an ID, replacing an earlier one.
    fn set_token(&self, server_id: String, token: String);
    /// Forgets what is kept under an ID.
    fn delete_token(&self, server_id: String);
}

struct Tokens(Arc<dyn SecureTokens>);

impl mavio_core::TokenStore for Tokens {
    fn token(&self, server_id: &str) -> Option<String> {
        self.0.token(server_id.to_owned())
    }
    fn set_token(&self, server_id: &str, token: &str) {
        self.0.set_token(server_id.to_owned(), token.to_owned());
    }
    fn delete_token(&self, server_id: &str) {
        self.0.delete_token(server_id.to_owned());
    }
}

/// What a server pushed, after which the app reloads what it shows of it.
#[derive(Debug, Clone, uniffi::Enum)]
pub enum ServerEvent {
    /// The stream came up; the app reloads what it shows of the server.
    Connected,
    /// Items of libraries changed.
    LibraryChanged {
        /// The libraries changed.
        library_ids: Vec<String>,
        /// The items added or changed.
        changed_item_ids: Vec<String>,
        /// The items removed.
        removed_item_ids: Vec<String>,
    },
    /// The user's data of items changed, from this device or another.
    UserDataChanged {
        /// The items.
        item_ids: Vec<String>,
    },
    /// The sessions of the user's devices changed.
    SessionsChanged,
    /// How far a library's scan has come, sent to administrators.
    ScanProgressChanged {
        /// The library.
        library_id: String,
        /// Its progress; none once the scan and the work it queued are
        /// done.
        progress: Option<ScanProgress>,
    },
}

/// How far a library's scan has come: it reads the library's folders,
/// then the files it found new or changed are probed and their items
/// refreshed.
#[derive(Debug, Clone, PartialEq, uniffi::Record)]
pub struct ScanProgress {
    /// Whether it reads the folders; else it probes and refreshes.
    pub reading_folders: bool,
    /// The folders read, and those expected.
    pub folders_done: i32,
    /// The folders expected.
    pub folders_total: i32,
    /// The probes and refreshes done.
    pub items_done: i32,
    /// The probes and refreshes queued.
    pub items_total: i32,
    /// The whole done, 0 to 1.
    pub fraction: f64,
}

impl ServerEvent {
    fn from_event(event: &Event) -> Option<Self> {
        Some(match event.kind.as_ref()? {
            Kind::Connected(_) => ServerEvent::Connected,
            Kind::LibraryChanged(c) => ServerEvent::LibraryChanged {
                library_ids: c.library_ids.clone(),
                changed_item_ids: c.changed_item_ids.clone(),
                removed_item_ids: c.removed_item_ids.clone(),
            },
            Kind::UserDataChanged(c) => ServerEvent::UserDataChanged {
                item_ids: c
                    .user_data
                    .iter()
                    .filter_map(|u| u.item_id.clone())
                    .collect(),
            },
            Kind::SessionsChanged(_) => ServerEvent::SessionsChanged,
            Kind::ScanProgressChanged(c) => ServerEvent::ScanProgressChanged {
                library_id: c.library_id.clone().unwrap_or_default(),
                progress: c.progress.as_option().map(|p| ScanProgress {
                    reading_folders: p.phase.as_ref().and_then(|p| p.as_known())
                        == Some(ScanPhase::SCAN_PHASE_FOLDERS),
                    folders_done: p.folders_done.unwrap_or_default(),
                    folders_total: p.folders_total.unwrap_or_default(),
                    items_done: p.items_done.unwrap_or_default(),
                    items_total: p.items_total.unwrap_or_default(),
                    fraction: p.fraction.unwrap_or_default(),
                }),
            },
            _ => return None,
        })
    }
}

/// Receives what the servers push. The app implements it.
#[uniffi::export(with_foreign)]
pub trait CoreListener: Send + Sync {
    /// A server's stream came up or went down, or the server signed the
    /// device out.
    fn server_state(&self, server_id: String, state: StreamState);
    /// A server sent an event.
    fn event(&self, server_id: String, event: ServerEvent);
    /// The servers changed as the Mavio account's servers were followed;
    /// the app reloads them.
    fn servers_changed(&self);
}

/// Receives what concerns SyncPlay from the servers' streams. The app
/// implements it and sets it with `Client::set_sync_play_listener`.
#[uniffi::export(with_foreign)]
pub trait SyncPlayListener: Send + Sync {
    /// A server's stream came up as the device's session, which the
    /// members of SyncPlay groups are.
    fn connected(&self, server_id: String, session_id: String);
    /// A server sent a SyncPlay group's change or command: an encoded
    /// `mavio.session.v1.SyncPlayUpdate`.
    fn update(&self, server_id: String, update: Vec<u8>);
}

/// The SyncPlay listener the app set, if any.
type SyncPlaySlot = Arc<Mutex<Option<Arc<dyn SyncPlayListener>>>>;

struct Listener(Arc<dyn CoreListener>, SyncPlaySlot);

impl mavio_core::Listener for Listener {
    fn server_state(&self, server_id: &str, state: StreamState) {
        self.0.server_state(server_id.to_owned(), state);
    }
    fn event(&self, server_id: &str, event: &Event) {
        let sync_play = self.1.lock().ok().and_then(|l| l.clone());
        if let Some(sync_play) = sync_play {
            match event.kind.as_ref() {
                Some(Kind::Connected(c)) => {
                    sync_play.connected(
                        server_id.to_owned(),
                        c.session_id.clone().unwrap_or_default(),
                    );
                }
                Some(Kind::SyncPlay(u)) => {
                    sync_play.update(server_id.to_owned(), u.encode_to_vec())
                }
                _ => {}
            }
        }
        if let Some(event) = ServerEvent::from_event(event) {
            self.0.event(server_id.to_owned(), event);
        }
    }
    fn servers_changed(&self) {
        self.0.servers_changed();
    }
}

/// Receives the responses of a server-streaming call, such as the
/// assistant's answers. The app implements it.
#[uniffi::export(with_foreign)]
pub trait StreamListener: Send + Sync {
    /// A response, encoded as protobuf.
    fn message(&self, body: Vec<u8>);
}

/// Receives Home as it fills in. The app implements it.
#[uniffi::export(with_foreign)]
pub trait HomeListener: Send + Sync {
    /// The rows of Home, all of them each time.
    fn rows(&self, rows: Vec<Row>);
}

struct Home(Arc<dyn HomeListener>);

impl mavio_core::HomeObserver for Home {
    fn rows(&self, rows: Vec<Row>) {
        self.0.rows(rows);
    }
}

/// A Quick Connect request: the device shows the code, the user enters it
/// on a device signed in to the server, and this device then signs in.
#[derive(uniffi::Object)]
pub struct QuickConnectRequest(mavio_core::QuickConnect);

#[uniffi::export]
impl QuickConnectRequest {
    /// Six digits to show.
    pub fn code(&self) -> String {
        self.0.code.clone()
    }

    /// When the request expires.
    pub fn expires(&self) -> SystemTime {
        self.0.expires
    }

    /// The server signed in to.
    pub fn server(&self) -> ServerInfo {
        self.0.server.clone()
    }
}

/// A link code of a Mavio account's sign-in: the device shows it and the
/// account approves it at mavio.dev/link.
#[derive(uniffi::Object)]
pub struct LinkCode(mavio_core::LinkCode);

#[uniffi::export]
impl LinkCode {
    /// The code to show, such as `WDJB-MJHT`.
    pub fn user_code(&self) -> String {
        self.0.user_code.clone()
    }

    /// Where to enter it.
    pub fn verification_uri(&self) -> String {
        self.0.verification_uri.clone()
    }

    /// The same with the code filled in, for a QR code.
    pub fn verification_uri_complete(&self) -> String {
        self.0.verification_uri_complete.clone()
    }

    /// When the code expires.
    pub fn expires(&self) -> SystemTime {
        self.0.expires
    }

    /// How often to ask whether it was approved.
    pub fn interval(&self) -> Duration {
        self.0.interval
    }
}

/// A Mavio account's sign-in in the browser: the app opens url, and
/// mavio.dev sends the browser back to a loopback address of the device.
#[derive(uniffi::Object)]
pub struct BrowserSignIn {
    sign_in: mavio_core::BrowserSignIn,
    cancelled: tokio::sync::Notify,
}

#[uniffi::export]
impl BrowserSignIn {
    /// The page of mavio.dev to open.
    pub fn url(&self) -> String {
        self.sign_in.url.clone()
    }

    /// Cancels the sign-in, as when the person closes the browser: the
    /// call finishing it fails with `NotFound`.
    pub fn cancel(&self) {
        self.cancelled.notify_one();
    }
}

/// How the server plays an item.
#[derive(Debug, Clone, Copy, uniffi::Enum)]
pub enum PlayKind {
    /// The file as it is.
    DirectPlay,
    /// The streams copied into a container the client plays.
    DirectStream,
    /// Re-encoded.
    Transcode,
}

/// A subtitle stream of a playback.
#[derive(Debug, Clone, uniffi::Record)]
pub struct SubtitleTrack {
    /// The stream's index in the media source, to select it.
    pub stream_index: i32,
    /// Its language.
    pub language: Option<String>,
    /// Its title.
    pub title: Option<String>,
    /// Whether it is the default.
    pub default: bool,
    /// Whether it is forced.
    pub forced: bool,
    /// The delivered format, such as "vtt".
    pub format: String,
    /// The file of a subtitle delivered on its own; unset when it is in
    /// the media.
    pub url: Option<String>,
    /// The languages of its text, ISO 639-2/B, more than one for a
    /// subtitle that is itself bilingual.
    pub languages: Vec<String>,
    /// The whole subtitle as WebVTT, for a text subtitle the server reads
    /// as a file, which a secondary subtitle is drawn from.
    pub text_url: Option<String>,
    /// The translator of a translation as it credits itself, such as
    /// "DeepSeek: DeepSeek V4 Flash"; unset for subtitles that were not
    /// translated.
    pub translator: Option<String>,
}

/// A playback the server started.
#[derive(Debug, Clone, uniffi::Record)]
pub struct PlaybackInfo {
    /// The media to play: the file, an HLS playlist or a progressive
    /// stream.
    pub url: String,
    /// How the server plays it.
    pub kind: PlayKind,
    /// The media source played.
    pub media_source_id: String,
    /// Where the media begins; the player starts there.
    pub start_position: Option<Duration>,
    /// The audio stream selected.
    pub audio_stream_index: Option<i32>,
    /// The subtitle stream selected, -1 for none.
    pub subtitle_stream_index: Option<i32>,
    /// The secondary subtitle stream, shown under the primary; -1 or unset
    /// for none.
    pub secondary_subtitle_stream_index: Option<i32>,
    /// The subtitle streams.
    pub subtitles: Vec<SubtitleTrack>,
}

/// A server's response to a procedure called through the core.
#[derive(Debug, Clone, uniffi::Record)]
pub struct ServerResponse {
    /// The response, encoded as protobuf.
    pub body: Vec<u8>,
    /// The server's base URL the core reached it at, which the paths the
    /// response holds, such as the signed URLs of images, are relative to.
    pub base_url: String,
}

/// A request of a server's plain HTTP path, such as a backup's file, for
/// the app to send itself.
#[derive(Debug, Clone, uniffi::Record)]
pub struct ServerRequest {
    /// The path resolved against the base URL the core reaches the server at.
    pub url: String,
    /// The session's access token, sent as a bearer token.
    pub token: String,
}

/// A playing item, which reports its progress.
#[derive(uniffi::Object)]
pub struct PlaybackSession {
    session: Arc<mavio_core::Session>,
    info: PlaybackInfo,
}

#[uniffi::export]
impl PlaybackSession {
    /// What to play.
    pub fn info(&self) -> PlaybackInfo {
        self.info.clone()
    }

    /// The player's position and whether it is paused; called on every
    /// tick, it reports every ten seconds and on pause and seek.
    pub async fn update(&self, position: Duration, paused: bool) -> Result<()> {
        let session = self.session.clone();
        Ok(run(async move { session.update(position, paused).await }).await?)
    }

    /// Chooses the secondary subtitle, -1 for none, without restarting the
    /// playback; the player draws it from its track's `text_url`.
    pub async fn select_secondary_subtitle(&self, stream_index: i32) -> Result<()> {
        let session = self.session.clone();
        Ok(run(async move { session.select_secondary_subtitle(stream_index).await }).await?)
    }

    /// Playback stopped at position, unset when played to the end.
    pub async fn stop(&self, position: Option<Duration>) -> Result<()> {
        let session = self.session.clone();
        Ok(run(async move { session.stop(position).await }).await?)
    }
}

fn playback_info(conn_url: impl Fn(&str) -> String, p: &mavio_core::Playback) -> PlaybackInfo {
    let r = &p.response;
    let text = |s: &Option<String>| s.clone().filter(|s| !s.is_empty());
    PlaybackInfo {
        url: p.url.clone(),
        kind: match r.method.as_ref().and_then(|m| m.as_known()) {
            Some(PlayMethod::PLAY_METHOD_TRANSCODE) => PlayKind::Transcode,
            Some(PlayMethod::PLAY_METHOD_DIRECT_STREAM) => PlayKind::DirectStream,
            _ => PlayKind::DirectPlay,
        },
        media_source_id: r.media_source_id.clone().unwrap_or_default(),
        start_position: r
            .start_position
            .as_option()
            .and_then(|d| Duration::try_from(d.clone()).ok()),
        audio_stream_index: r.audio_stream_index,
        subtitle_stream_index: r.subtitle_stream_index,
        secondary_subtitle_stream_index: r.secondary_subtitle_stream_index,
        subtitles: r
            .subtitles
            .iter()
            .map(|s| SubtitleTrack {
                stream_index: s.stream_index.unwrap_or_default(),
                language: text(&s.language),
                title: text(&s.title),
                default: s.default.unwrap_or_default(),
                forced: s.forced.unwrap_or_default(),
                format: s.format.clone().unwrap_or_default(),
                url: (s.method.as_ref().and_then(|m| m.as_known())
                    == Some(SubtitleMethod::SUBTITLE_METHOD_EXTERNAL))
                .then(|| text(&s.url).map(|u| conn_url(&u)))
                .flatten(),
                languages: s.languages.clone(),
                text_url: text(&s.text_url).map(|u| conn_url(&u)),
                translator: text(&s.translator),
            })
            .collect(),
    }
}

/// The core of an app: its servers, their event streams, the data of its
/// screens, playback and downloads.
#[derive(uniffi::Object)]
pub struct Client(Arc<Core>, SyncPlaySlot);

impl Client {
    /// Runs a call of the core on its runtime.
    async fn call<T, F>(&self, f: impl FnOnce(Arc<Core>) -> F) -> Result<T>
    where
        T: Send + 'static,
        F: Future<Output = mavio_core::Result<T>> + Send + 'static,
    {
        Ok(run(f(self.0.clone())).await?)
    }
}

#[uniffi::export]
impl Client {
    /// The core with its offline store at database_path, signed in with
    /// the tokens of tokens, as device; what the servers push goes to
    /// listener.
    #[uniffi::constructor]
    pub fn new(
        database_path: String,
        device: DeviceInfo,
        tokens: Arc<dyn SecureTokens>,
        listener: Arc<dyn CoreListener>,
    ) -> Result<Arc<Self>> {
        let store = Arc::new(Store::open(database_path)?);
        let sync_play = SyncPlaySlot::default();
        let core = Core::new(
            store,
            Arc::new(Tokens(tokens)),
            device,
            Arc::new(Listener(listener, sync_play.clone())),
        );
        Ok(Arc::new(Client(Arc::new(core), sync_play)))
    }

    /// Sends what concerns SyncPlay from the servers' streams to listener,
    /// from the next event on.
    pub fn set_sync_play_listener(&self, listener: Arc<dyn SyncPlayListener>) {
        if let Ok(mut slot) = self.1.lock() {
            *slot = Some(listener);
        }
    }

    /// Follows the event streams of every signed-in server; the app calls
    /// it when it comes to the foreground.
    pub fn start(&self) -> Result<()> {
        let _rt = runtime().enter();
        Ok(self.0.start()?)
    }

    /// Stops the event streams; the app calls it when it goes to the
    /// background.
    pub fn stop(&self) {
        self.0.stop();
    }

    /// The servers, in the user's order.
    pub fn servers(&self) -> Result<Vec<ServerRecord>> {
        Ok(self.0.servers().list()?)
    }

    /// Whether the device holds a token of a server; without one the user
    /// signs in again.
    pub fn signed_in(&self, server_id: String) -> bool {
        self.0.servers().signed_in(&server_id)
    }

    /// The state of a server's stream, unknown before it first connects.
    pub fn server_state(&self, server_id: String) -> Option<StreamState> {
        self.0.server_state(&server_id)
    }

    /// Orders the servers as the user arranged them.
    pub fn order_servers(&self, server_ids: Vec<String>) -> Result<()> {
        Ok(self.0.servers().order(&server_ids)?)
    }

    /// Finds the servers on the local network that answer within wait.
    pub async fn discover(&self, wait: Duration) -> Result<Vec<FoundServer>> {
        Ok(run(mavio_core::discover(wait)).await?)
    }

    /// Asks the server at an address who it is.
    pub async fn probe(&self, address: String) -> Result<ServerInfo> {
        self.call(|c| async move { c.servers().probe(&address).await })
            .await
    }

    /// Signs in to a server with a name and password, adding it.
    pub async fn sign_in(
        &self,
        address: String,
        name: String,
        password: String,
    ) -> Result<ServerRecord> {
        self.call(|c| async move { c.sign_in(&address, &name, &password).await })
            .await
    }

    /// Creates the first user of a new server and signs in as them.
    pub async fn create_first_user(
        &self,
        address: String,
        name: String,
        password: String,
    ) -> Result<ServerRecord> {
        self.call(|c| async move { c.create_first_user(&address, &name, &password).await })
            .await
    }

    /// Starts signing in to a server with Quick Connect.
    pub async fn start_quick_connect(&self, address: String) -> Result<Arc<QuickConnectRequest>> {
        let qc = self
            .call(|c| async move { c.servers().start_quick_connect(&address).await })
            .await?;
        Ok(Arc::new(QuickConnectRequest(qc)))
    }

    /// Asks whether a Quick Connect request was authorized, signing in when
    /// it was.
    pub async fn poll_quick_connect(
        &self,
        request: Arc<QuickConnectRequest>,
    ) -> Result<Option<ServerRecord>> {
        self.call(|c| async move { c.poll_quick_connect(&request.0).await })
            .await
    }

    /// Authorizes another device's Quick Connect code on a server this
    /// device is signed in to.
    pub async fn authorize_quick_connect(&self, server_id: String, code: String) -> Result<()> {
        self.call(|c| async move { c.servers().authorize_quick_connect(&server_id, &code).await })
            .await
    }

    /// The users of a standalone server whom its session can switch to.
    pub async fn switchable_users(&self, server_id: String) -> Result<Vec<SwitchableUser>> {
        self.call(|c| async move { c.switchable_users(&server_id).await })
            .await
    }

    /// Switches a standalone server's session to another of its users, with
    /// their PIN when they have one; a wrong PIN is PermissionDenied.
    pub async fn switch_user(
        &self,
        server_id: String,
        user_id: String,
        pin: Option<String>,
    ) -> Result<ServerRecord> {
        self.call(|c| async move { c.switch_user(&server_id, &user_id, pin.as_deref()).await })
            .await
    }

    /// How the user signs in to a server.
    pub async fn security(&self, server_id: String) -> Result<AccountSecurity> {
        self.call(|c| async move { c.servers().security(&server_id).await })
            .await
    }

    /// Changes the user's own password on a server, with the current one.
    pub async fn set_password(
        &self,
        server_id: String,
        current: String,
        new: String,
    ) -> Result<()> {
        self.call(|c| async move { c.servers().set_password(&server_id, &current, &new).await })
            .await
    }

    /// Sets the user's four-digit PIN on a server, or removes it when pin
    /// is empty.
    pub async fn set_pin(&self, server_id: String, pin: String) -> Result<()> {
        self.call(|c| async move { c.servers().set_pin(&server_id, &pin).await })
            .await
    }

    /// Begins setting up an authenticator app on a server.
    pub async fn start_totp(&self, server_id: String) -> Result<TotpSetup> {
        self.call(|c| async move { c.servers().start_totp(&server_id).await })
            .await
    }

    /// Finishes setting up an authenticator app with a code from it.
    pub async fn confirm_totp(&self, server_id: String, code: String) -> Result<()> {
        self.call(|c| async move { c.servers().confirm_totp(&server_id, &code).await })
            .await
    }

    /// Turns the user's authenticator app off on a server.
    pub async fn delete_totp(&self, server_id: String) -> Result<()> {
        self.call(|c| async move { c.servers().delete_totp(&server_id).await })
            .await
    }

    /// Deletes one of the user's passkeys on a server.
    pub async fn delete_passkey(&self, server_id: String, passkey_id: String) -> Result<()> {
        self.call(|c| async move { c.servers().delete_passkey(&server_id, &passkey_id).await })
            .await
    }

    /// The user's devices signed in to a server.
    pub async fn devices(&self, server_id: String) -> Result<Vec<DeviceSession>> {
        self.call(|c| async move { c.servers().devices(&server_id).await })
            .await
    }

    /// Asks another of the user's devices signed in to a server to do
    /// something, such as pause.
    pub async fn send_command(
        &self,
        server_id: String,
        session_id: String,
        command: RemoteCommand,
    ) -> Result<()> {
        self.call(|c| async move {
            c.servers()
                .send_command(&server_id, &session_id, &command)
                .await
        })
        .await
    }

    /// Signs one of the user's other devices out of a server.
    pub async fn sign_out_device(&self, server_id: String, session_id: String) -> Result<()> {
        self.call(|c| async move { c.servers().sign_out_device(&server_id, &session_id).await })
            .await
    }

    /// Calls a unary procedure of a server signed in to as its session, for
    /// the screens the core does not model, such as the settings; the
    /// procedure is its path, such as "/mavio.system.v1.SystemService/GetSystemInfo",
    /// and the request and response are encoded as protobuf.
    pub async fn call_server(
        &self,
        server_id: String,
        procedure: String,
        request: Vec<u8>,
    ) -> Result<ServerResponse> {
        let (body, base_url) = self
            .call(|c| async move { c.call(&server_id, &procedure, request).await })
            .await?;
        Ok(ServerResponse { body, base_url })
    }

    /// Calls a server-streaming procedure of a server signed in to as its
    /// session, as `call_server` a unary one, giving listener each response
    /// as it comes; answers with the base URL it reached the server at once
    /// the stream ends. Cancelling the call ends the stream.
    pub async fn call_server_stream(
        &self,
        server_id: String,
        procedure: String,
        request: Vec<u8>,
        listener: Arc<dyn StreamListener>,
    ) -> Result<String> {
        self.call(|c| async move {
            c.call_stream(&server_id, &procedure, request, |body| {
                listener.message(body)
            })
            .await
        })
        .await
    }

    /// A request of a server's plain HTTP path signed in to as its session,
    /// such as "system/backups/<name>": its URL and an access token that is
    /// fresh for a while.
    pub async fn server_request(&self, server_id: String, path: String) -> Result<ServerRequest> {
        let (url, token) = self
            .call(|c| async move { c.authorize(&server_id, &path).await })
            .await?;
        Ok(ServerRequest { url, token })
    }

    /// The user's playback preferences, as the first server signed in to
    /// keeps them.
    pub async fn playback_preferences(&self) -> Result<PlaybackPreferences> {
        self.call(|c| async move { c.playback_preferences().await })
            .await
    }

    /// Saves the user's playback preferences to every server signed in to.
    pub async fn set_playback_preferences(&self, preferences: PlaybackPreferences) -> Result<()> {
        self.call(|c| async move { c.set_playback_preferences(&preferences).await })
            .await
    }

    /// Gives kinds of the user's devices a subtitle appearance on every
    /// server signed in to, or, with none, takes them back to their
    /// defaults.
    pub async fn set_subtitle_appearance(
        &self,
        kinds: Vec<mavio_core::DeviceKind>,
        appearance: Option<mavio_core::SubtitleAppearance>,
    ) -> Result<PlaybackPreferences> {
        self.call(|c| async move { c.set_subtitle_appearance(&kinds, appearance).await })
            .await
    }

    /// The Mavio account signed in, if any.
    pub fn account(&self) -> Option<Account> {
        self.0.account()
    }

    /// What the device is signed in with, which decides whether the app
    /// shows its sign-in.
    pub fn sign_in_state(&self) -> Result<SignInState> {
        Ok(self.0.sign_in_state()?)
    }

    /// Starts signing a Mavio account in with a link code, at the
    /// mavio.dev whose API is api, as client_id, such as `dev.mavio.ios`.
    pub async fn start_link(&self, api: String, client_id: String) -> Result<Arc<LinkCode>> {
        let link = self
            .call(|c| async move { c.start_link(&api, &client_id).await })
            .await?;
        Ok(Arc::new(LinkCode(link)))
    }

    /// Asks once whether a link code was approved; once it was, signs the
    /// account in and follows its servers. An expired code is `NotFound`,
    /// a denied one `PermissionDenied`.
    pub async fn poll_link(&self, link: Arc<LinkCode>) -> Result<Option<Account>> {
        self.call(|c| async move { c.poll_link(&link.0).await })
            .await
    }

    /// The link code of another device in text the camera read or a link
    /// the app opened, such as `https://mavio.dev/link?code=WDJB-MJHT`,
    /// for the account signed in here; none without one, or for anything
    /// but its mavio.dev's link page.
    pub fn link_code_in(&self, text: String) -> Option<String> {
        self.0.link_code_in(&text)
    }

    /// Looks up another device's link code for the account signed in here
    /// to approve. An unknown, answered or expired code is `NotFound`.
    pub async fn check_link(&self, user_code: String) -> Result<LinkRequest> {
        self.call(|c| async move { c.check_link(&user_code).await })
            .await
    }

    /// Approves another device's link code, signing it in as the account
    /// signed in here, or denies it.
    pub async fn answer_link(&self, user_code: String, approve: bool) -> Result<()> {
        self.call(|c| async move { c.answer_link(&user_code, approve).await })
            .await
    }

    /// Starts signing a Mavio account in in the browser, at the mavio.dev
    /// whose API is api, as client_id.
    pub async fn start_browser_sign_in(
        &self,
        api: String,
        client_id: String,
    ) -> Result<Arc<BrowserSignIn>> {
        let sign_in = self
            .call(|c| async move { c.start_browser_sign_in(&api, &client_id).await })
            .await?;
        Ok(Arc::new(BrowserSignIn {
            sign_in,
            cancelled: tokio::sync::Notify::new(),
        }))
    }

    /// Waits for the browser to come back from a sign-in, signs the
    /// account in and follows its servers. One the account declined is
    /// `PermissionDenied`, one cancelled `NotFound`.
    pub async fn finish_browser_sign_in(&self, sign_in: Arc<BrowserSignIn>) -> Result<Account> {
        self.call(|c| async move {
            tokio::select! {
                r = c.finish_browser_sign_in(&sign_in.sign_in) => r,
                () = sign_in.cancelled.notified() => {
                    Err(mavio_core::Error::NotFound("the sign-in was cancelled".into()))
                }
            }
        })
        .await
    }

    /// Starts signing a Mavio account in in the browser, at the mavio.dev
    /// whose API is api, as client_id, for the app to receive the browser at
    /// redirect_uri itself, such as a URI of its own scheme.
    pub fn start_app_sign_in(
        &self,
        api: String,
        client_id: String,
        redirect_uri: String,
    ) -> Arc<BrowserSignIn> {
        Arc::new(BrowserSignIn {
            sign_in: self.0.start_app_sign_in(&api, &client_id, &redirect_uri),
            cancelled: tokio::sync::Notify::new(),
        })
    }

    /// Signs the account in from the URL the browser came back to, and
    /// follows its servers. One the account declined is `PermissionDenied`.
    pub async fn finish_app_sign_in(
        &self,
        sign_in: Arc<BrowserSignIn>,
        callback: String,
    ) -> Result<Account> {
        self.call(|c| async move { c.finish_app_sign_in(&sign_in.sign_in, &callback).await })
            .await
    }

    /// Follows the Mavio account's servers now: signs in to those it
    /// newly reaches and forgets those it no longer does.
    pub async fn sync_account(&self) -> Result<()> {
        self.call(|c| async move { c.sync_account().await }).await
    }

    /// The members of the Mavio account's Home whom the device may switch
    /// to (docs/accounts.md §3.6), the administrator first and the account
    /// signed in marked current; none without a Mavio account or a Home.
    pub async fn home_members(&self) -> Result<Vec<SwitchableUser>> {
        self.call(|c| async move { c.home_members().await }).await
    }

    /// Switches the Mavio account to another member of its Home, with the
    /// member's PIN when it has one, or its password once mavio.dev asks
    /// for it (HomeSwitchError.PasswordRequired): the previous account's
    /// servers are signed out of and forgotten, and the member's followed.
    /// Answers with the member's account.
    pub async fn switch_home_member(
        &self,
        account_id: String,
        pin: Option<String>,
        password: Option<String>,
    ) -> Result<Account, HomeSwitchError> {
        let core = self.0.clone();
        Ok(run(async move {
            core.switch_home_member(&account_id, pin.as_deref(), password.as_deref())
                .await
        })
        .await?)
    }

    /// Signs out: of the Mavio account and its servers, or of every server
    /// signed in to without one.
    pub async fn sign_out(&self) -> Result<()> {
        self.call(|c| async move { c.sign_out().await }).await
    }

    /// Asks a server its name and version again, as after an administrator
    /// renames it, and keeps them.
    pub async fn refresh_server_info(&self, server_id: String) -> Result<ServerRecord> {
        self.call(|c| async move { c.servers().refresh_info(&server_id).await })
            .await
    }

    /// Signs out of a server and forgets it.
    pub async fn remove_server(&self, server_id: String) -> Result<()> {
        self.call(|c| async move { c.remove(&server_id).await })
            .await
    }

    /// Loads Home from every server at once, giving listener the rows
    /// each time a server answers.
    pub async fn load_home(&self, listener: Arc<dyn HomeListener>) -> Result<()> {
        self.call(|c| async move { c.home(&Home(listener)).await })
            .await
    }

    /// More items of a row, from offset.
    pub async fn hub(
        &self,
        server_id: String,
        hub_id: String,
        offset: u32,
        limit: u32,
    ) -> Result<Page> {
        self.call(|c| async move { c.hub(&server_id, &hub_id, offset, limit).await })
            .await
    }

    /// A library's Recommended tab.
    pub async fn recommended(&self, server_id: String, library_id: String) -> Result<Vec<Row>> {
        self.call(|c| async move { c.recommended(&server_id, &library_id).await })
            .await
    }

    /// Searches one server; its error is in the results.
    pub async fn search_server(&self, server_id: String, query: String) -> Result<SearchResults> {
        self.call(|c| async move { c.search_server(&server_id, &query).await })
            .await
    }

    /// Searches every server at once, the results in the user's order of
    /// servers.
    pub async fn search(&self, query: String) -> Result<Vec<SearchResults>> {
        self.call(|c| async move { c.search(&query).await }).await
    }

    /// A server's libraries.
    pub async fn libraries(&self, server_id: String) -> Result<Libraries> {
        self.call(|c| async move { c.libraries(&server_id).await })
            .await
    }

    /// A page of a library's grid.
    pub async fn library_items(
        &self,
        server_id: String,
        library_id: String,
        sort: Sort,
        filter: Filter,
        offset: u32,
        limit: u32,
    ) -> Result<Page> {
        self.call(|c| async move {
            c.library_items(&server_id, &library_id, sort, &filter, offset, limit)
                .await
        })
        .await
    }

    /// An item's details.
    pub async fn details(&self, server_id: String, item_id: String) -> Result<Details> {
        self.call(|c| async move { c.details(&server_id, &item_id).await })
            .await
    }

    /// A person of a server's library and what it credits them in.
    pub async fn person(&self, server_id: String, person_id: String) -> Result<PersonDetails> {
        self.call(|c| async move { c.person(&server_id, &person_id).await })
            .await
    }

    /// Marks an item played or unplayed.
    pub async fn set_played(&self, server_id: String, item_id: String, played: bool) -> Result<()> {
        self.call(|c| async move { c.set_played(&server_id, &item_id, played).await })
            .await
    }

    /// Marks an item a favorite or not.
    pub async fn set_favorite(
        &self,
        server_id: String,
        item_id: String,
        favorite: bool,
    ) -> Result<()> {
        self.call(|c| async move { c.set_favorite(&server_id, &item_id, favorite).await })
            .await
    }

    /// Starts playing an item with what the client plays.
    pub async fn play(
        &self,
        server_id: String,
        item_id: String,
        capabilities: Capabilities,
        options: PlaybackOptions,
    ) -> Result<Arc<PlaybackSession>> {
        let session = self
            .call(|c| async move {
                c.reporter()
                    .start(&server_id, &item_id, capabilities.into(), options)
                    .await
            })
            .await?;
        let conn = self.0.servers().connection(&session.playback().server_id)?;
        let info = playback_info(|u| conn.url(u), session.playback());
        Ok(Arc::new(PlaybackSession {
            session: Arc::new(session),
            info,
        }))
    }

    /// Records progress made without the server, such as of a downloaded
    /// item played offline, sent when the server answers; position is
    /// unset when it was played to the end.
    pub async fn played_offline(
        &self,
        server_id: String,
        item_id: String,
        position: Option<Duration>,
    ) -> Result<()> {
        self.call(|c| async move {
            c.reporter()
                .played_offline(&server_id, &item_id, position)
                .await
        })
        .await
    }

    /// The downloads, in the order they were queued.
    pub fn downloads(&self) -> Result<Vec<DownloadEntry>> {
        Ok(self.0.download_entries()?)
    }

    /// Queues an item for download and returns the transfer to start.
    pub async fn add_download(
        &self,
        server_id: String,
        item_id: String,
        capabilities: Capabilities,
    ) -> Result<Transfer> {
        self.call(|c| async move {
            c.downloads()
                .add(&server_id, &item_id, capabilities.into())
                .await
        })
        .await
    }

    /// The transfer of a paused or failed download.
    pub async fn resume_download(
        &self,
        server_id: String,
        item_id: String,
        capabilities: Capabilities,
    ) -> Result<Transfer> {
        self.call(|c| async move {
            c.downloads()
                .resume(&server_id, &item_id, capabilities.into())
                .await
        })
        .await
    }

    /// A transfer started or moved on: the file, relative to the app's
    /// downloads folder, and the bytes so far.
    pub fn download_progress(
        &self,
        server_id: String,
        item_id: String,
        file: String,
        received: u64,
        total: u64,
    ) -> Result<()> {
        self.0
            .downloads()
            .progress(&server_id, &item_id, &file, received, total)?;
        Ok(())
    }

    /// A transfer completed.
    pub fn download_finished(&self, server_id: String, item_id: String) -> Result<()> {
        self.0.downloads().finished(&server_id, &item_id)?;
        Ok(())
    }

    /// A transfer failed.
    pub fn download_failed(&self, server_id: String, item_id: String, error: String) -> Result<()> {
        self.0.downloads().failed(&server_id, &item_id, &error)?;
        Ok(())
    }

    /// The user paused a transfer.
    pub fn download_paused(&self, server_id: String, item_id: String) -> Result<()> {
        self.0.downloads().paused(&server_id, &item_id)?;
        Ok(())
    }

    /// Forgets a download, returning its file for the app to delete.
    pub fn remove_download(&self, server_id: String, item_id: String) -> Result<String> {
        Ok(self.0.downloads().remove(&server_id, &item_id)?)
    }

    /// Searches online streaming platforms connected to a server.
    pub async fn search_online_music(
        &self,
        server_id: String,
        query: String,
    ) -> Result<Vec<MusicTrackItem>> {
        let rows = self
            .call(|c| async move { c.search_online_music(&server_id, &query).await })
            .await?;
        Ok(rows.into_iter().map(MusicTrackItem::from).collect())
    }

    /// Persists a pinned canonical track <-> streaming source mapping.
    #[allow(clippy::too_many_arguments)]
    pub async fn bind_track_source(
        &self,
        server_id: String,
        item_id: String,
        plugin_id: String,
        external_id_key: String,
        external_id: String,
        title: String,
        artist: String,
        duration_ms: i64,
        pinned: bool,
    ) -> Result<()> {
        self.call(|c| async move {
            c.bind_track_source(
                &server_id,
                &item_id,
                &plugin_id,
                &external_id_key,
                &external_id,
                &title,
                &artist,
                duration_ms,
                pinned,
            )
            .await
        })
        .await
    }

    /// Creates a collaborative Music Jam room on a server.
    pub async fn create_jam_session(
        &self,
        server_id: String,
        name: String,
    ) -> Result<JamSessionInfo> {
        let room = self
            .call(|c| async move { c.create_jam_session(&server_id, &name).await })
            .await?;
        Ok(JamSessionInfo::from(room))
    }

    /// Joins an existing collaborative Music Jam room by code.
    pub async fn join_jam_session(
        &self,
        server_id: String,
        code: String,
    ) -> Result<JamSessionInfo> {
        let room = self
            .call(|c| async move { c.join_jam_session(&server_id, &code).await })
            .await?;
        Ok(JamSessionInfo::from(room))
    }

    /// Polls live state of an active collaborative Music Jam room.
    pub async fn get_jam_session(&self, server_id: String, code: String) -> Result<JamSessionInfo> {
        let room = self
            .call(|c| async move { c.get_jam_session(&server_id, &code).await })
            .await?;
        Ok(JamSessionInfo::from(room))
    }

    /// Leaves an active collaborative Music Jam room.
    pub async fn leave_jam_session(&self, server_id: String, code: String) -> Result<()> {
        self.call(|c| async move { c.leave_jam_session(&server_id, &code).await })
            .await
    }

    /// Updates synchronized playback state for a Music Jam room.
    pub async fn update_jam_playback(
        &self,
        server_id: String,
        code: String,
        current_index: i32,
        playing: bool,
        position_ms: i64,
    ) -> Result<JamSessionInfo> {
        let room = self
            .call(|c| async move {
                c.update_jam_playback(&server_id, &code, current_index, playing, position_ms)
                    .await
            })
            .await?;
        Ok(JamSessionInfo::from(room))
    }

    /// Appends a track to a collaborative Music Jam room queue.
    pub async fn add_jam_queue_track(
        &self,
        server_id: String,
        code: String,
        track: MusicTrackItem,
    ) -> Result<JamSessionInfo> {
        let entry: mavio_core::MusicQueueEntry = track.into();
        let room = self
            .call(|c| async move { c.add_jam_queue_track(&server_id, &code, &entry).await })
            .await?;
        Ok(JamSessionInfo::from(room))
    }

    /// Removes a track entry from a collaborative Music Jam room queue.
    pub async fn remove_jam_queue_track(
        &self,
        server_id: String,
        code: String,
        entry_id: String,
    ) -> Result<JamSessionInfo> {
        let room = self
            .call(|c| async move { c.remove_jam_queue_track(&server_id, &code, &entry_id).await })
            .await?;
        Ok(JamSessionInfo::from(room))
    }

    /// Loads the user's cross-device mixed music queue from a server.
    pub async fn load_mixed_play_queue(
        &self,
        server_id: String,
        device_id: String,
    ) -> Result<MusicQueueSnapshot> {
        let st = self
            .call(|c| async move { c.load_mixed_play_queue(&server_id, &device_id).await })
            .await?;
        Ok(MusicQueueSnapshot::from(st))
    }

    /// Persists the user's cross-device mixed music queue to a server.
    pub async fn save_mixed_play_queue(
        &self,
        server_id: String,
        device_id: String,
        snapshot: MusicQueueSnapshot,
        position_ms: i64,
    ) -> Result<()> {
        let st: mavio_core::MusicQueueState = snapshot.into();
        self.call(|c| async move {
            c.save_mixed_play_queue(&server_id, &device_id, &st, position_ms)
                .await
        })
        .await
    }

    /// Lists local/cloud and streaming Music Videos from a server.
    #[allow(clippy::too_many_arguments)]
    pub async fn list_online_music_videos(
        &self,
        server_id: String,
        plugin_id: String,
        artist_id: String,
        title: String,
        artist: String,
        browse_kind: String,
        limit: i32,
        language: String,
    ) -> Result<Vec<MusicVideoCard>> {
        let list = self
            .call(|c| async move {
                c.list_online_music_videos(
                    &server_id,
                    &plugin_id,
                    &artist_id,
                    &title,
                    &artist,
                    &browse_kind,
                    limit,
                    &language,
                )
                .await
            })
            .await?;
        Ok(list.into_iter().map(MusicVideoCard::from).collect())
    }

    /// Enables or disables dedicated Music Space filtering for Video Home,
    /// Continue Watching hubs, and Video Search.
    pub fn set_supports_music_space(&self, enabled: bool) {
        self.0.set_supports_music_space(enabled);
    }

    /// Reports whether dedicated Music Space filtering is enabled.
    pub fn supports_music_space(&self) -> bool {
        self.0.supports_music_space()
    }

    /// Resolves a Music Video into a playable stream or local item.
    /// CarPlay and Android Auto pass `prefer_audio_only = true` to enforce audio-only safety.
    #[allow(clippy::too_many_arguments)]
    pub async fn resolve_online_music_video(
        &self,
        server_id: String,
        plugin_id: String,
        mv_id: String,
        track_id: String,
        local_track_id: String,
        title: String,
        artist: String,
        max_height: i32,
        prefer_audio_only: bool,
    ) -> Result<MusicVideoResolution> {
        let res = self
            .call(|c| async move {
                c.resolve_online_music_video(
                    &server_id,
                    &plugin_id,
                    &mv_id,
                    &track_id,
                    &local_track_id,
                    &title,
                    &artist,
                    max_height,
                    prefer_audio_only,
                )
                .await
            })
            .await?;
        Ok(MusicVideoResolution::from(res))
    }
}

/// Active playback mode of a music queue (`Audio` vs `Mv`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, uniffi::Enum)]
pub enum MusicPlaybackSurface {
    /// Standard studio audio playback.
    Audio,
    /// Music Video playback mode.
    Mv,
}

impl From<mavio_core::MusicPlaybackMode> for MusicPlaybackSurface {
    fn from(m: mavio_core::MusicPlaybackMode) -> Self {
        match m {
            mavio_core::MusicPlaybackMode::Audio => Self::Audio,
            mavio_core::MusicPlaybackMode::Mv => Self::Mv,
        }
    }
}

impl From<MusicPlaybackSurface> for mavio_core::MusicPlaybackMode {
    fn from(m: MusicPlaybackSurface) -> Self {
        match m {
            MusicPlaybackSurface::Audio => Self::Audio,
            MusicPlaybackSurface::Mv => Self::Mv,
        }
    }
}

/// Music Video metadata card exposed to native Apple/Android clients.
#[derive(Debug, Clone, uniffi::Record)]
pub struct MusicVideoCard {
    /// Owning plugin ID (`"local"` for local library MVs).
    pub plugin_id: String,
    /// Platform display name.
    pub plugin_name: String,
    /// Video identifier.
    pub mv_id: String,
    /// Video title.
    pub title: String,
    /// Artist display string.
    pub artist: String,
    /// Thumbnail URL.
    pub cover_url: String,
    /// Duration in milliseconds.
    pub duration_ms: i64,
    /// Resolution label (`"4K"`, `"1080p"`, etc.).
    pub resolution_label: String,
    /// Version kind (`"mv"`, `"live"`, `"concert"`).
    pub video_kind: String,
    /// Matched authorized local item ID.
    pub local_item_id: String,
    /// Optional paired audio track ID.
    pub track_id: String,
}

impl From<mavio_core::MusicVideoItem> for MusicVideoCard {
    fn from(v: mavio_core::MusicVideoItem) -> Self {
        Self {
            plugin_id: v.plugin_id,
            plugin_name: v.plugin_name,
            mv_id: v.mv_id,
            title: v.title,
            artist: v.artist,
            cover_url: v.cover_url,
            duration_ms: v.duration_ms,
            resolution_label: v.resolution_label,
            video_kind: v.video_kind,
            local_item_id: v.local_item_id,
            track_id: v.track_id,
        }
    }
}

/// One selectable quality tier of a resolved Music Video.
#[derive(Debug, Clone, uniffi::Record)]
pub struct MusicVideoQuality {
    /// Vertical height in pixels.
    pub height: i32,
    /// Display label (`"1080p"`, `"4K"`, etc.).
    pub label: String,
    /// Video codec hint.
    pub codec: String,
    /// Bitrate in kbps.
    pub bitrate_kbps: i32,
}

/// Resolved Music Video playback target exposed to native clients.
#[derive(Debug, Clone, uniffi::Record)]
pub struct MusicVideoResolution {
    /// Matched local/cloud item ID when available.
    pub local_item_id: String,
    /// Server-relative stream path (`/music/video/<grant>` or `/music/stream/<grant>`).
    pub stream_path: String,
    /// `"progressive"`, `"hls"`, `"dash_separate"`, or `"audio_only"`.
    pub stream_kind: String,
    /// MIME content type.
    pub content_type: String,
    /// Vertical resolution height in pixels.
    pub height: i32,
    /// Resolution label.
    pub resolution_label: String,
    /// Duration in milliseconds.
    pub duration_ms: i64,
    /// Source display label.
    pub source_name: String,
    /// Separate audio stream path for `dash_separate` streams.
    pub audio_stream_path: String,
    /// Available quality tiers for resolution switching.
    pub qualities: Vec<MusicVideoQuality>,
}

impl From<mavio_core::ResolvedMusicVideo> for MusicVideoResolution {
    fn from(r: mavio_core::ResolvedMusicVideo) -> Self {
        Self {
            local_item_id: r.local_item_id,
            stream_path: r.stream_path,
            stream_kind: r.stream_kind,
            content_type: r.content_type,
            height: r.height,
            resolution_label: r.resolution_label,
            duration_ms: r.duration_ms,
            source_name: r.source_name,
            audio_stream_path: r.audio_stream_path,
            qualities: r
                .qualities
                .into_iter()
                .map(|q| MusicVideoQuality {
                    height: q.height,
                    label: q.label,
                    codec: q.codec,
                    bitrate_kbps: q.bitrate_kbps,
                })
                .collect(),
        }
    }
}

/// Repeat mode of a native music queue.
#[derive(Debug, Clone, Copy, PartialEq, Eq, uniffi::Enum)]
pub enum MusicRepeat {
    /// Stop at the end of the queue.
    Off,
    /// Loop the entire queue.
    All,
    /// Repeat the active track.
    One,
}

impl From<mavio_core::MusicRepeatMode> for MusicRepeat {
    fn from(m: mavio_core::MusicRepeatMode) -> Self {
        match m {
            mavio_core::MusicRepeatMode::Off => Self::Off,
            mavio_core::MusicRepeatMode::All => Self::All,
            mavio_core::MusicRepeatMode::One => Self::One,
        }
    }
}

impl From<MusicRepeat> for mavio_core::MusicRepeatMode {
    fn from(m: MusicRepeat) -> Self {
        match m {
            MusicRepeat::Off => Self::Off,
            MusicRepeat::All => Self::All,
            MusicRepeat::One => Self::One,
        }
    }
}

/// Serializable snapshot of a mixed music queue for cross-device cloud sync.
#[derive(Debug, Clone, uniffi::Record)]
pub struct MusicQueueSnapshot {
    /// Ordered mixed tracks.
    pub entries: Vec<MusicTrackItem>,
    /// Active track index.
    pub current_index: u32,
    /// Shuffle toggle.
    pub shuffle: bool,
    /// Repeat mode.
    pub repeat: MusicRepeat,
    /// Active playback mode (`Audio` vs `Mv`).
    pub playback_mode: MusicPlaybackSurface,
}

impl From<mavio_core::MusicQueueState> for MusicQueueSnapshot {
    fn from(s: mavio_core::MusicQueueState) -> Self {
        Self {
            entries: s.entries.into_iter().map(MusicTrackItem::from).collect(),
            current_index: s.current_index as u32,
            shuffle: s.shuffle,
            repeat: s.repeat.into(),
            playback_mode: s.playback_mode.into(),
        }
    }
}

impl From<MusicQueueSnapshot> for mavio_core::MusicQueueState {
    fn from(s: MusicQueueSnapshot) -> Self {
        let mut st = mavio_core::MusicQueueState::default();
        st.set_queue(
            s.entries.into_iter().map(Into::into).collect(),
            s.current_index as usize,
        );
        st.shuffle = s.shuffle;
        st.repeat = s.repeat.into();
        st.playback_mode = s.playback_mode.into();
        st
    }
}

/// A unified local/cloud or online streaming track exposed to Swift/Kotlin apps.
#[derive(Debug, Clone, uniffi::Record)]
pub struct MusicTrackItem {
    /// Server-assigned queue/Jam entry ID (for removing from a Jam room).
    pub entry_id: String,
    /// Local library item UUID when present.
    pub item_id: String,
    /// Streaming plugin ID.
    pub plugin_id: String,
    /// Streaming platform display name.
    pub plugin_name: String,
    /// External ID key.
    pub external_id_key: String,
    /// Platform track ID.
    pub external_id: String,
    /// Track title.
    pub title: String,
    /// Artist display string.
    pub artist: String,
    /// Album title.
    pub album: String,
    /// Artwork URL.
    pub cover_url: String,
    /// Duration in milliseconds.
    pub duration_ms: i64,
    /// Matched local library item ID.
    pub local_item_id: String,
    /// Whether the track is unavailable on its origin platform.
    pub unavailable: bool,
    /// Entry media type (`"audio"` or `"video"`).
    pub media_type: String,
    /// Streaming MV identifier when available.
    pub mv_id: String,
    /// Matched authorized local `KindMusicVideo` item ID when available.
    pub local_mv_item_id: String,
}

impl From<mavio_core::MusicQueueEntry> for MusicTrackItem {
    fn from(e: mavio_core::MusicQueueEntry) -> Self {
        Self {
            entry_id: e.entry_id,
            item_id: e.item_id,
            plugin_id: e.plugin_id,
            plugin_name: e.plugin_name,
            external_id_key: e.external_id_key,
            external_id: e.external_id,
            title: e.title,
            artist: e.artist,
            album: e.album,
            cover_url: e.cover_url,
            duration_ms: e.duration_ms,
            local_item_id: e.local_item_id,
            unavailable: e.unavailable,
            media_type: e.media_type,
            mv_id: e.mv_id,
            local_mv_item_id: e.local_mv_item_id,
        }
    }
}

impl From<MusicTrackItem> for mavio_core::MusicQueueEntry {
    fn from(e: MusicTrackItem) -> Self {
        Self {
            entry_id: e.entry_id,
            item_id: e.item_id,
            plugin_id: e.plugin_id,
            plugin_name: e.plugin_name,
            external_id_key: e.external_id_key,
            external_id: e.external_id,
            title: e.title,
            artist: e.artist,
            album: e.album,
            cover_url: e.cover_url,
            duration_ms: e.duration_ms,
            local_item_id: e.local_item_id,
            unavailable: e.unavailable,
            media_type: e.media_type,
            mv_id: e.mv_id,
            local_mv_item_id: e.local_mv_item_id,
        }
    }
}

/// Collaborative Music Jam room snapshot exposed to native clients.
#[derive(Debug, Clone, uniffi::Record)]
pub struct JamSessionInfo {
    /// Short 6-character join code.
    pub code: String,
    /// Display name of the Jam room.
    pub name: String,
    /// Host user ID.
    pub host_user_id: String,
    /// Host display name.
    pub host_name: String,
    /// Active participant names.
    pub participant_names: Vec<String>,
    /// Shared mixed queue.
    pub queue: Vec<MusicTrackItem>,
    /// Active track index.
    pub current_index: i32,
    /// Whether playback is currently active.
    pub playing: bool,
    /// Synchronized position in milliseconds.
    pub position_ms: i64,
}

impl From<mavio_core::JamRoom> for JamSessionInfo {
    fn from(r: mavio_core::JamRoom) -> Self {
        Self {
            code: r.code,
            name: r.name,
            host_user_id: r.host_user_id,
            host_name: r.host_name,
            participant_names: r.participant_names,
            queue: r.queue.into_iter().map(MusicTrackItem::from).collect(),
            current_index: r.current_index,
            playing: r.playing,
            position_ms: r.position_ms,
        }
    }
}

/// Stateful cross-platform music queue controller for native clients (iOS,
/// macOS, tvOS, Android, Android TV, CarPlay, Android Auto).
#[derive(uniffi::Object)]
pub struct MusicQueueController(Mutex<mavio_core::MusicQueueState>);

#[uniffi::export]
impl MusicQueueController {
    /// Creates an empty music queue controller.
    #[uniffi::constructor]
    pub fn new() -> Arc<Self> {
        Arc::new(Self(Mutex::new(mavio_core::MusicQueueState::default())))
    }

    /// Replaces the queue and activates `start_index`.
    pub fn set_queue(&self, entries: Vec<MusicTrackItem>, start_index: u32) {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.set_queue(
            entries.into_iter().map(Into::into).collect(),
            start_index as usize,
        );
    }

    /// Returns the currently active track, if any.
    pub fn current(&self) -> Option<MusicTrackItem> {
        let guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.current().cloned().map(Into::into)
    }

    /// Returns a full snapshot of the queue state for cloud persistence.
    pub fn snapshot(&self) -> MusicQueueSnapshot {
        let guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        MusicQueueSnapshot::from(guard.clone())
    }

    /// Restores queue state from a cloud snapshot.
    pub fn restore(&self, snapshot: MusicQueueSnapshot) {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        *guard = snapshot.into();
    }

    /// Appends tracks to the end of the queue.
    pub fn enqueue(&self, entries: Vec<MusicTrackItem>) {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.enqueue(entries.into_iter().map(Into::into).collect());
    }

    /// Inserts tracks immediately after the active track.
    pub fn insert_next(&self, entries: Vec<MusicTrackItem>) {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.insert_next(entries.into_iter().map(Into::into).collect());
    }

    /// Removes the track at `index`.
    pub fn remove_at(&self, index: u32) {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.remove_at(index as usize);
    }

    /// Moves a track from `from_index` to `to_index`.
    pub fn move_item(&self, from_index: u32, to_index: u32) {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.move_item(from_index as usize, to_index as usize);
    }

    /// Clears the entire queue.
    pub fn clear(&self) {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.clear();
    }

    /// Advances to the next playable track (auto-skipping unavailable items).
    pub fn advance(&self, natural_end: bool) -> Option<MusicTrackItem> {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.advance(natural_end).cloned().map(Into::into)
    }

    /// Steps back to the previous track (rewinding shuffle history when shuffled).
    pub fn previous(&self, position_ms: i64) -> Option<MusicTrackItem> {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.previous(position_ms).cloned().map(Into::into)
    }

    /// Toggles shuffle mode and returns the new state.
    pub fn set_shuffle(&self, enabled: bool) {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.shuffle = enabled;
    }

    /// Sets repeat mode (`Off`, `All`, `One`).
    pub fn set_repeat(&self, mode: MusicRepeat) {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.repeat = mode.into();
    }

    /// Cycles repeat mode (`Off -> All -> One -> Off`) and returns the new mode.
    pub fn cycle_repeat(&self) -> MusicRepeat {
        let mut guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        guard.repeat = guard.repeat.next();
        guard.repeat.into()
    }

    /// Returns the next `lookahead` upcoming tracks to pre-cache.
    pub fn precache_window(&self, lookahead: u32, cached_keys: Vec<String>) -> Vec<MusicTrackItem> {
        let guard = self.0.lock().unwrap_or_else(|e| e.into_inner());
        let cached: std::collections::HashSet<String> = cached_keys.into_iter().collect();
        guard
            .precache_window(lookahead as usize, &cached)
            .into_iter()
            .map(Into::into)
            .collect()
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Mutex;

    use super::*;

    #[derive(Default)]
    struct Memory(Mutex<Vec<(String, String)>>);

    impl SecureTokens for Memory {
        fn token(&self, server_id: String) -> Option<String> {
            let tokens = self.0.lock().unwrap();
            tokens
                .iter()
                .find(|(s, _)| *s == server_id)
                .map(|(_, t)| t.clone())
        }
        fn set_token(&self, server_id: String, token: String) {
            self.0.lock().unwrap().push((server_id, token));
        }
        fn delete_token(&self, server_id: String) {
            self.0.lock().unwrap().retain(|(s, _)| *s != server_id);
        }
    }

    struct Quiet;

    impl CoreListener for Quiet {
        fn server_state(&self, _: String, _: StreamState) {}
        fn event(&self, _: String, _: ServerEvent) {}
        fn servers_changed(&self) {}
    }

    #[test]
    fn calls_run_on_the_cores_runtime_from_any_executor() {
        let dir = std::env::temp_dir().join(format!("mavio-uniffi-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let core = Client::new(
            dir.join("core.db").to_string_lossy().into_owned(),
            DeviceInfo {
                id: "dev".into(),
                name: "Test".into(),
                client: "test".into(),
                client_version: "0".into(),
            },
            Arc::new(Memory::default()),
            Arc::new(Quiet),
        )
        .unwrap();
        core.start().unwrap();
        assert!(core.servers().unwrap().is_empty());
        // A plain executor without a Tokio runtime, as the apps' are.
        let found = block_on(core.search("x".into())).unwrap();
        assert!(found.is_empty());
        let wrong = block_on(core.probe("ftp://example.com".into()));
        assert!(
            matches!(wrong, Err(CoreError::Invalid { .. })),
            "got = {wrong:?}"
        );
        // Windows keeps the directory while the database is open.
        core.stop();
        drop(core);
        std::fs::remove_dir_all(dir).unwrap();
    }

    /// Polls a future on this thread until it is ready.
    fn block_on<T>(f: impl Future<Output = T>) -> T {
        use std::task::{Context, Poll, Wake, Waker};

        struct Thread(std::thread::Thread);
        impl Wake for Thread {
            fn wake(self: Arc<Self>) {
                self.0.unpark();
            }
        }
        let waker = Waker::from(Arc::new(Thread(std::thread::current())));
        let mut cx = Context::from_waker(&waker);
        let mut f = std::pin::pin!(f);
        loop {
            if let Poll::Ready(v) = f.as_mut().poll(&mut cx) {
                return v;
            }
            std::thread::park();
        }
    }

    #[derive(Default)]
    struct Recorder(Mutex<Vec<(String, String, Vec<u8>)>>);

    impl SyncPlayListener for Recorder {
        fn connected(&self, server_id: String, session_id: String) {
            self.0
                .lock()
                .unwrap()
                .push((server_id, session_id, Vec::new()));
        }
        fn update(&self, server_id: String, update: Vec<u8>) {
            self.0
                .lock()
                .unwrap()
                .push((server_id, String::new(), update));
        }
    }

    #[test]
    fn sync_play_listener_gets_the_session_and_the_groups_updates() {
        use mavio_api::proto::mavio::session::v1::{Connected, SyncPlayGroup, SyncPlayUpdate};

        let slot = SyncPlaySlot::default();
        let listener = Listener(Arc::new(Quiet), slot.clone());
        let connected = Event {
            kind: Some(Kind::Connected(Box::new(Connected {
                session_id: Some("s1".into()),
                ..Default::default()
            }))),
            ..Default::default()
        };
        // Nothing reaches a listener before it is set.
        mavio_core::Listener::event(&listener, "srv", &connected);
        let recorder = Arc::new(Recorder::default());
        *slot.lock().unwrap() = Some(recorder.clone());
        mavio_core::Listener::event(&listener, "srv", &connected);
        let update = SyncPlayUpdate {
            group: SyncPlayGroup {
                id: Some("g1".into()),
                ..Default::default()
            }
            .into(),
            ..Default::default()
        };
        let pushed = Event {
            kind: Some(Kind::SyncPlay(Box::new(update.clone()))),
            ..Default::default()
        };
        mavio_core::Listener::event(&listener, "srv", &pushed);
        let got = recorder.0.lock().unwrap().clone();
        let want = vec![
            ("srv".to_owned(), "s1".to_owned(), Vec::new()),
            ("srv".to_owned(), String::new(), update.encode_to_vec()),
        ];
        assert_eq!(got, want, "got = {got:?}, want = {want:?}");
    }
}
