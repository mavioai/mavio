package core

import (
	"context"
	"iter"
	"time"
)

// Store gives access to all repositories. Implementations live in libs/store;
// everything else depends only on these interfaces.
//
// Repository methods return errors wrapping ErrNotFound, ErrConflict or
// ErrInvalid where applicable.
type Store interface {
	Libraries() LibraryRepository
	Items() ItemRepository
	MediaSources() MediaSourceRepository
	Images() ImageRepository
	People() PersonRepository
	Users() UserRepository
	Credentials() CredentialRepository
	UserData() UserDataRepository
	AuthSessions() AuthSessionRepository
	Jobs() JobQueue
	Scans() ScanRepository
	PluginConfigs() PluginConfigRepository
	PluginContainers() PluginContainerRepository
	PluginAccounts() PluginAccountRepository
	DisplayPreferences() DisplayPreferencesRepository
	Settings() SettingsRepository
	APIKeys() APIKeyRepository
	Invitations() InvitationRepository
	Activities() ActivityRepository
	Proxies() ProxyRepository
	Trickplay() TrickplayRepository
	Localizations() LocalizationRepository
	MediaSegments() MediaSegmentRepository
	QualityDefinitions() QualityDefinitionRepository
	QualityProfiles() QualityProfileRepository
	CustomFormats() CustomFormatRepository
	DelayProfiles() DelayProfileRepository
	ReleaseProfiles() ReleaseProfileRepository
	TitleRules() TitleRuleRepository
	LibraryRules() LibraryRuleRepository
	Wanted() WantedRepository
	EpisodeStates() EpisodeStateRepository
	Downloads() DownloadRepository
	History() HistoryRepository
	Blocklist() BlocklistRepository
	PendingReleases() PendingReleaseRepository
	ExtraFiles() ExtraFileRepository
	DownloadPathMappings() DownloadPathMappingRepository
	SubtitleProfiles() SubtitleProfileRepository
	SubtitleProfileAssignments() SubtitleProfileAssignmentRepository
	SubtitleHistory() SubtitleHistoryRepository
	SubtitleBlocklist() SubtitleBlocklistRepository
	SubtitleSearchAttempts() SubtitleSearchAttemptRepository
	SubtitleWanted() SubtitleWantedRepository
	Requests() RequestRepository
	Issues() IssueRepository
	BlockedTitles() BlockedTitleRepository
	StorageJobs() StorageJobRepository
	Studios() StudioRepository
	Genres() GenreRepository
	ImportLists() ImportListRepository
	MetadataCandidates() MetadataCandidateRepository
	AudioAnalyses() AudioAnalysisRepository
	UserLibrary() UserLibraryRepository
	PlayEvents() PlayEventRepository
	PlayQueues() PlayQueueRepository
	Flows() FlowRepository
	MusicTaste() MusicTasteRepository
	MixedPlaylists() MixedPlaylistRepository
	TrackSourceMappings() TrackSourceMappingRepository
	PhotoAssets() PhotoAssetRepository
	PhotoAlbums() PhotoAlbumRepository
	PhotoPeople() PhotoPersonRepository
	PhotoShares() PhotoShareRepository
	PhotoMemories() PhotoMemoryRepository
	PhotoSync() PhotoSyncRepository
	PhotoTags() PhotoTagRepository
	PhotoExtras() PhotoExtrasRepository

	// InTx runs fn in a transaction. The Store passed to fn is bound to the
	// transaction; fn's error rolls it back.
	InTx(ctx context.Context, fn func(tx Store) error) error
}

// LibraryRepository stores libraries.
type LibraryRepository interface {
	Get(ctx context.Context, id ID) (Library, error)
	List(ctx context.Context) ([]Library, error)
	Create(ctx context.Context, lib *Library) error
	Update(ctx context.Context, lib *Library) error
	// Delete removes the library and all its items.
	Delete(ctx context.Context, id ID) error
}

// ItemRepository stores items.
type ItemRepository interface {
	Get(ctx context.Context, id ID) (Item, error)
	// GetMany loads items by ID in batched queries; missing IDs are omitted.
	GetMany(ctx context.Context, ids []ID) (map[ID]Item, error)
	GetByPath(ctx context.Context, libraryID ID, path string) (Item, error)
	// GetByCode returns the JAV work of a library by its code key,
	// virtual ones included.
	GetByCode(ctx context.Context, libraryID ID, codeKey string) (Item, error)
	Query(ctx context.Context, q ItemQuery) (Page[Item], error)
	// Walk streams every item matching q, ignoring Limit and Offset.
	Walk(ctx context.Context, q ItemQuery) iter.Seq2[Item, error]
	// Upsert inserts or replaces items by ID.
	Upsert(ctx context.Context, items ...Item) error
	// Delete removes items together with their descendants, extras, media
	// sources, images, credits and user data.
	Delete(ctx context.Context, ids ...ID) error
	// MarkSeen sets the scan generation of the library's present items
	// whose path is prefix or lies below it; missing items stay missing. A
	// scan calls it for folders it could not read, so their items stay as
	// they were.
	MarkSeen(ctx context.Context, libraryID ID, prefix string, generation int64) error
	// Touch sets the scan generation of the library's items with exactly
	// these paths and clears their missing state, for folders a scan found
	// unchanged.
	Touch(ctx context.Context, libraryID ID, generation int64, paths ...string) error
	// MarkMissing marks the library's items with a path that the scan of
	// the given generation did not see as missing since now, and returns
	// the IDs of those it marked.
	MarkMissing(ctx context.Context, libraryID ID, generation int64, now time.Time) ([]ID, error)
	// PurgeMissing deletes the library's items missing since before, with
	// what Delete removes, and returns their IDs.
	PurgeMissing(ctx context.Context, libraryID ID, before time.Time) ([]ID, error)
	// Links lists the entries of a collection or playlist in order.
	Links(ctx context.Context, containerID ID) ([]Link, error)
	// ReplaceLinks sets the entries of a collection or playlist, in order,
	// removing any others.
	ReplaceLinks(ctx context.Context, containerID ID, links []Link) error
	// Values lists distinct attribute values (genres, studios, …) or
	// production years with their item counts, ranked by relevance when
	// q.Search is set and by name otherwise.
	Values(ctx context.Context, q ValueQuery) ([]ValueCount, error)
}

// MediaSourceRepository stores the media sources of items.
type MediaSourceRepository interface {
	ListForItem(ctx context.Context, itemID ID) ([]MediaSource, error)
	// ListForItems lists the media sources of several items at once; items
	// without sources are absent.
	ListForItems(ctx context.Context, itemIDs []ID) (map[ID][]MediaSource, error)
	// Replace sets the item's media sources, removing any others.
	Replace(ctx context.Context, itemID ID, sources []MediaSource) error
}

// ImageRepository stores images of items and people.
type ImageRepository interface {
	// Get returns ErrNotFound for unknown images.
	Get(ctx context.Context, id ID) (Image, error)
	ListForOwner(ctx context.Context, ownerID ID) ([]Image, error)
	// ListForOwners lists the images of several owners at once; owners
	// without images are absent.
	ListForOwners(ctx context.Context, ownerIDs []ID) (map[ID][]Image, error)
	// Replace sets the owner's images, removing any others.
	Replace(ctx context.Context, ownerID ID, images []Image) error
}

// PersonRepository stores people and their credits.
type PersonRepository interface {
	Get(ctx context.Context, id ID) (Person, error)
	// FindByName matches the name case-insensitively.
	FindByName(ctx context.Context, name string) (Person, error)
	Upsert(ctx context.Context, people ...Person) error
	// Search lists the people credited on the items q selects, with their
	// item counts, ranked by relevance when q.Search is set and by sort
	// name otherwise.
	Search(ctx context.Context, q PersonQuery) ([]PersonCount, error)
	// Match finds the people name and externalIDs may be, by the first
	// of these that finds any: an external ID, the name, an alias; names
	// match case-insensitively, and SingleWordName names only by external
	// ID.
	Match(ctx context.Context, name string, externalIDs map[Provider]string) ([]Person, error)
	// Merge moves the aliases, external IDs, credits, images and follows
	// of source to target, adds source's name as an alias, and deletes
	// source.
	Merge(ctx context.Context, sourceID, targetID ID) error
	CreditsForItem(ctx context.Context, itemID ID) ([]Credit, error)
	// ReplaceCredits sets the item's credits, removing any others.
	ReplaceCredits(ctx context.Context, itemID ID, credits []Credit) error
}

// UserRepository stores user accounts.
type UserRepository interface {
	Get(ctx context.Context, id ID) (User, error)
	// GetByName matches the name case-insensitively.
	GetByName(ctx context.Context, name string) (User, error)
	// GetByAccountID returns the user of a Mavio account.
	GetByAccountID(ctx context.Context, accountID string) (User, error)
	List(ctx context.Context) ([]User, error)
	Create(ctx context.Context, u *User) error
	Update(ctx context.Context, u *User) error
	Delete(ctx context.Context, id ID) error
}

// CredentialRepository stores users' credentials. A user has at most one
// credential of each kind but passkeys.
type CredentialRepository interface {
	// List returns the user's credentials, oldest first.
	List(ctx context.Context, userID ID) ([]Credential, error)
	// Get returns the user's credential of a single kind.
	Get(ctx context.Context, userID ID, kind CredentialKind) (Credential, error)
	// Put adds a credential or updates the one with its ID; a credential
	// of a single kind replaces the user's other one.
	Put(ctx context.Context, c *Credential) error
	// Delete removes the user's credentials of kind; it is not an error
	// when there are none.
	Delete(ctx context.Context, userID ID, kind CredentialKind) error
	// Remove removes one credential.
	Remove(ctx context.Context, id ID) error
}

// AuthSessionRepository stores signed-in clients.
type AuthSessionRepository interface {
	// Create adds a session, replacing the user's session on the same
	// device; it hides adult content when the device's other sessions do.
	Create(ctx context.Context, s *AuthSession) error
	// Get returns ErrNotFound for unknown sessions.
	Get(ctx context.Context, id ID) (AuthSession, error)
	// ListForUser returns the user's sessions, most recently seen first.
	ListForUser(ctx context.Context, userID ID) ([]AuthSession, error)
	// Touch records activity.
	Touch(ctx context.Context, id ID, at time.Time) error
	// Switch makes the session the user's, keeping switcher as the
	// administrator who may switch it again.
	Switch(ctx context.Context, id, userID, switcher ID) error
	// SetHideAdult sets HideAdult on every session of a device.
	SetHideAdult(ctx context.Context, deviceID string, hide bool) error
	Delete(ctx context.Context, id ID) error
	// PurgeIdle deletes the sessions last seen before a time and returns
	// how many it deleted.
	PurgeIdle(ctx context.Context, before time.Time) (int, error)
}

// UserDataRepository stores per-user item state.
type UserDataRepository interface {
	// Get returns ErrNotFound when the user has no state for the item.
	Get(ctx context.Context, userID, itemID ID) (UserData, error)
	// GetMany returns the state for the given items, omitting items without
	// state.
	GetMany(ctx context.Context, userID ID, itemIDs []ID) (map[ID]UserData, error)
	Put(ctx context.Context, d *UserData) error
}

// ScanRepository stores the state of library scans.
type ScanRepository interface {
	// NextGeneration starts a scan of the library and returns its
	// generation, one more than the last.
	NextGeneration(ctx context.Context, libraryID ID) (int64, error)
	// Folder returns the state a scan recorded for a folder.
	Folder(ctx context.Context, libraryID ID, path string) (FolderState, error)
	// PutFolders records folder states, replacing any for the same paths.
	PutFolders(ctx context.Context, folders ...FolderState) error
	// DeleteFolders removes the library's folder states below generation,
	// left by folders that are gone.
	DeleteFolders(ctx context.Context, libraryID ID, before int64) error
}

// FolderState is what a scan saw of a folder: its identity and
// modification time, which tell the next scan whether to list it again,
// and its entries.
type FolderState struct {
	LibraryID ID
	Path      string
	// ModTime and FileID (inode and device, or the Windows file ID) change
	// when entries are added, removed or renamed.
	ModTime    time.Time
	FileID     string
	Entries    []FolderEntry
	Generation int64
}

// FolderEntry is a file or folder in a folder.
type FolderEntry struct {
	Name    string
	IsDir   bool
	Size    int64
	ModTime time.Time
}

// JobQueue is a durable queue of background jobs.
type JobQueue interface {
	// Enqueue adds a pending job, or does nothing when a pending job has the
	// same UniqueKey. A job running with the key does not keep it from
	// being added; it is leased once that one is done. It reports whether
	// the job was added.
	Enqueue(ctx context.Context, job *Job) (bool, error)
	// Lease claims the highest-priority due job of one of the kinds for
	// owner until now+ttl; a pending job waits while a job with its
	// UniqueKey is running, so that two never run at once. It returns
	// ErrNotFound when no job is due.
	Lease(ctx context.Context, owner string, kinds []string, ttl time.Duration) (Job, error)
	// Extend renews a lease held by owner.
	Extend(ctx context.Context, id ID, owner string, ttl time.Duration) error
	// Release returns a leased job to pending on graceful shutdown without
	// consuming an attempt, preserving its RunAt so it is resumed ahead of
	// newer pending jobs. If a pending job with the same UniqueKey already
	// exists, the released job is completed so that the queued one runs next.
	Release(ctx context.Context, id ID, owner string) error
	// Complete marks a leased job succeeded, with the summary of what it
	// did (Job.Result), which may be empty.
	Complete(ctx context.Context, id ID, owner, result string) error
	// Fail records a failed attempt; the job is retried after RetryDelay,
	// or what RetryAfter of cause tells when that is longer, until
	// MaxAttempts is reached, then marked failed. A job queued with
	// the same UniqueKey while it ran stands for its retry: it is marked
	// failed at once.
	Fail(ctx context.Context, id ID, owner string, cause error) error
	// Cancel marks a pending job canceled immediately with reason, freeing its
	// UniqueKey without waiting for a worker to lease it. It reports whether
	// the job was pending and canceled.
	Cancel(ctx context.Context, id ID, reason string) (bool, error)
	// List returns the jobs q selects, most recently created first.
	List(ctx context.Context, q JobQuery) (Page[Job], error)
	// Purge deletes the jobs that finished before a time, succeeded or
	// failed, and reports how many.
	Purge(ctx context.Context, before time.Time) (int, error)
}

// SettingsRepository stores the server settings.
type SettingsRepository interface {
	// Get returns DefaultServerSettings until settings are stored.
	Get(ctx context.Context) (ServerSettings, error)
	// Put validates and stores the settings, setting UpdatedAt.
	Put(ctx context.Context, s *ServerSettings) error
	// Accounts returns the account settings, zero until stored.
	Accounts(ctx context.Context) (AccountSettings, error)
	// PutAccounts validates and stores the account settings.
	PutAccounts(ctx context.Context, a *AccountSettings) error
}

// APIKeyRepository stores API keys.
type APIKeyRepository interface {
	Create(ctx context.Context, k *APIKey) error
	// GetByTokenHash returns ErrNotFound for unknown tokens.
	GetByTokenHash(ctx context.Context, hash []byte) (APIKey, error)
	// List returns all keys, newest first.
	List(ctx context.Context) ([]APIKey, error)
	// Touch records a use.
	Touch(ctx context.Context, id ID, at time.Time) error
	Delete(ctx context.Context, id ID) error
}

// InvitationRepository stores invitation links.
type InvitationRepository interface {
	Create(ctx context.Context, inv *Invitation) error
	// GetByTokenHash returns ErrNotFound for unknown tokens.
	GetByTokenHash(ctx context.Context, hash []byte) (Invitation, error)
	// List returns all invitations, newest first.
	List(ctx context.Context) ([]Invitation, error)
	// Use counts a use of an invitation that is usable at now; ErrNotFound
	// when it is unknown, used up or expired.
	Use(ctx context.Context, id ID, now time.Time) error
	Delete(ctx context.Context, id ID) error
	// PurgeExpired deletes the invitations that expired before a time.
	PurgeExpired(ctx context.Context, before time.Time) (int, error)
}

// ActivityRepository stores the activity log.
type ActivityRepository interface {
	Add(ctx context.Context, a *Activity) error
	// List returns the activities q selects, newest first.
	List(ctx context.Context, q ActivityQuery) (Page[Activity], error)
	// Purge deletes the activities before a time and reports how many.
	Purge(ctx context.Context, before time.Time) (int, error)
}

// ProxyRepository stores the server's proxies.
type ProxyRepository interface {
	// List returns the proxies ordered by name.
	List(ctx context.Context) ([]Proxy, error)
	// Get returns ErrNotFound for an unknown proxy.
	Get(ctx context.Context, id ID) (Proxy, error)
	// Put inserts or replaces a proxy by ID after Validate. A proxy with
	// the name, ignoring case, or the Key of another is ErrConflict,
	// naming the other.
	Put(ctx context.Context, p *Proxy) error
	// Delete returns ErrNotFound for an unknown proxy.
	Delete(ctx context.Context, id ID) error
}

// PluginConfigRepository stores plugin configurations.
type PluginConfigRepository interface {
	// Get returns ErrNotFound for a plugin never configured.
	Get(ctx context.Context, pluginID string) (PluginConfig, error)
	// Put stores the configuration, replacing the plugin's earlier one.
	Put(ctx context.Context, c *PluginConfig) error
	// Delete removes a plugin's configuration; none is no error.
	Delete(ctx context.Context, pluginID string) error
}

// PluginContainerRepository stores what the server keeps of plugins'
// container dependencies.
type PluginContainerRepository interface {
	// List returns a plugin's dependencies ordered by name.
	List(ctx context.Context, pluginID string) ([]PluginContainer, error)
	// Put stores a dependency, replacing the earlier one of its name.
	Put(ctx context.Context, c *PluginContainer) error
	// Delete removes a plugin's dependency of the name, or all of the
	// plugin's when the name is empty; none is no error.
	Delete(ctx context.Context, pluginID, name string) error
}

// DisplayPreferencesRepository stores display preferences.
type DisplayPreferencesRepository interface {
	// Get returns ErrNotFound when the user never set preferences for the
	// client's view.
	Get(ctx context.Context, userID ID, client, view string) (DisplayPreferences, error)
	// Put stores the preferences, replacing those of the same user, client
	// and view.
	Put(ctx context.Context, p *DisplayPreferences) error
}

// TrickplayRepository stores the trickplay sheets' descriptions.
type TrickplayRepository interface {
	// Put stores the description at its width, replacing the earlier one.
	Put(ctx context.Context, t *Trickplay) error
	// List returns an item's descriptions, narrowest first.
	List(ctx context.Context, itemID ID) ([]Trickplay, error)
	// Delete removes an item's descriptions.
	Delete(ctx context.Context, itemID ID) error
}

// LocalizationRepository stores items' localizations; deleting an item
// deletes its localizations.
type LocalizationRepository interface {
	// Get returns an item's localization in a language, or ErrNotFound.
	Get(ctx context.Context, itemID ID, language string) (ItemLocalization, error)
	// GetMany returns the localizations of items in a language by item;
	// items without one are absent.
	GetMany(ctx context.Context, itemIDs []ID, language string) (map[ID]ItemLocalization, error)
	// Languages returns the languages an item has localizations in, in
	// order.
	Languages(ctx context.Context, itemID ID) ([]string, error)
	// Put stores a localization, replacing the item's earlier one in its
	// language.
	Put(ctx context.Context, l *ItemLocalization) error
}

// MediaSegmentRepository stores media segments.
type MediaSegmentRepository interface {
	// List returns an item's segments by start.
	List(ctx context.Context, itemID ID) ([]MediaSegment, error)
	// Replace sets an item's segments, removing any others.
	Replace(ctx context.Context, itemID ID, segments []MediaSegment) error
}

// AudioAnalysisRepository stores per-track acoustic analysis results.
type AudioAnalysisRepository interface {
	Get(ctx context.Context, itemID ID) (AudioAnalysis, error)
	GetMany(ctx context.Context, itemIDs []ID) (map[ID]AudioAnalysis, error)
	Put(ctx context.Context, a *AudioAnalysis) error
	// ListAll returns all analyzed tracks in the given library (or all libraries when NilID).
	ListAll(ctx context.Context, libraryID ID, limit int) ([]AudioAnalysis, error)
	Delete(ctx context.Context, itemID ID) error
}

// UserLibraryRepository stores users' personal music library shelves.
type UserLibraryRepository interface {
	Add(ctx context.Context, entry *UserLibraryEntry) error
	Remove(ctx context.Context, userID, itemID ID) error
	Has(ctx context.Context, userID, itemID ID) (bool, error)
	List(ctx context.Context, userID ID, kind ItemKind, limit, offset int) ([]UserLibraryEntry, int, error)
	SetPinned(ctx context.Context, userID, itemID ID, pinned bool) error
}

// PlayEventQuery filters play history events.
type PlayEventQuery struct {
	UserID          ID
	ItemID          ID
	Since           *time.Time
	Until           *time.Time
	ExcludeImported bool
	// ExcludeConcerts omits long-form concert PlayEvents from audio stats and
	// acoustic taste clustering while keeping them in Recently Played.
	ExcludeConcerts bool
	Limit           int
	Offset          int
}

// PlayEventRepository stores append-only listening events.
type PlayEventRepository interface {
	Add(ctx context.Context, ev *PlayEvent) error
	List(ctx context.Context, q PlayEventQuery) ([]PlayEvent, int, error)
	Unscrobbled(ctx context.Context, limit int, userIDs ...ID) ([]PlayEvent, error)
	MarkScrobbled(ctx context.Context, ids ...ID) error
}

// PlayQueueRepository stores users' persistent cross-device playback queues.
type PlayQueueRepository interface {
	Get(ctx context.Context, userID ID, deviceID string) (PlayQueue, error)
	GetLatest(ctx context.Context, userID ID) (PlayQueue, error)
	Put(ctx context.Context, q *PlayQueue) error
	Delete(ctx context.Context, userID ID, deviceID string) error
}

// FlowRepository stores managed rotating discovery Flow configurations.
type FlowRepository interface {
	Get(ctx context.Context, id ID) (FlowConfig, error)
	ListForUser(ctx context.Context, userID ID) ([]FlowConfig, error)
	ListDue(ctx context.Context, now time.Time) ([]FlowConfig, error)
	Put(ctx context.Context, f *FlowConfig) error
	Delete(ctx context.Context, id ID) error
}

// MusicTasteRepository stores users' computed Sound Groups & taste profiles.
type MusicTasteRepository interface {
	Get(ctx context.Context, userID ID) (MusicTasteProfile, error)
	Put(ctx context.Context, p *MusicTasteProfile) error
}

// MixedPlaylistRepository stores ordered cross-source entries (local items and
// streaming track references) belonging to Mavio playlists.
type MixedPlaylistRepository interface {
	List(ctx context.Context, playlistID ID) ([]MixedPlaylistEntry, error)
	Add(ctx context.Context, playlistID ID, entries []MixedPlaylistEntry) ([]MixedPlaylistEntry, error)
	Remove(ctx context.Context, playlistID ID, entryIDs ...ID) error
	// BindOnlineItem upgrades matching online-only playlist entries to reference
	// the newly archived local item ID, returning the number of rows updated.
	BindOnlineItem(ctx context.Context, pluginID, externalID string, itemID ID) (int, error)
}

// TrackSourceMappingRepository persists canonical track <-> streaming platform
// source bindings, including per-user pinned overrides and global mappings.
type TrackSourceMappingRepository interface {
	Get(ctx context.Context, id ID) (TrackSourceMapping, error)
	Upsert(ctx context.Context, m *TrackSourceMapping) error
	// UnpinForPlugin clears pinned=true on other mappings matching the same
	// scope, mediaType, plugin, and canonical key or item ID so re-binding
	// replaces old pins without affecting the other media type.
	UnpinForPlugin(ctx context.Context, userScope, canonicalKey string, itemID ID, mediaType, pluginID string) error
	ListByCanonicalKey(ctx context.Context, key string, userScopes ...string) ([]TrackSourceMapping, error)
	ListByItemID(ctx context.Context, itemID ID, userScopes ...string) ([]TrackSourceMapping, error)
	ListByExternal(ctx context.Context, pluginID, externalID string, userScopes ...string) ([]TrackSourceMapping, error)
	Delete(ctx context.Context, id ID) error
	// DeleteByExternal removes all mappings pointing at (pluginID, externalID),
	// e.g. when a local KindMusicVideo item is deleted from the library.
	DeleteByExternal(ctx context.Context, pluginID, externalID string) error
}

// PluginAccountRepository stores encrypted external account credentials managed
// on behalf of plugins implementing CAPABILITY_ACCOUNT_LINK.
type PluginAccountRepository interface {
	Get(ctx context.Context, pluginID, provider, scope string) (PluginAccountCredential, error)
	// ListForScope returns all account credentials matching the given scopes
	// (for example, a user's ID and SharedAccountScope).
	ListForScopes(ctx context.Context, scopes ...string) ([]PluginAccountCredential, error)
	// ListByPlugin returns all account credentials for a plugin matching the
	// given scopes; empty scopes returns every row for the plugin.
	ListByPlugin(ctx context.Context, pluginID string, scopes ...string) ([]PluginAccountCredential, error)
	// ListRenewable returns connected/expiring renewable credentials whose
	// expiry is on or before before.
	ListRenewable(ctx context.Context, before time.Time) ([]PluginAccountCredential, error)
	Put(ctx context.Context, cred *PluginAccountCredential) error
	Delete(ctx context.Context, pluginID, provider, scope string) error
	DeleteByPlugin(ctx context.Context, pluginID string) error
	DeleteByUser(ctx context.Context, userID ID) error
}

// PhotoAssetRepository stores PhotoAsset, AssetExif, AssetEdit, PhotoStack,
// AssetOcr and PhotoEmbedding records, and serves columnar timeline, map and
// duplicate queries.
type PhotoAssetRepository interface {
	Get(ctx context.Context, itemID ID) (PhotoAssetWithExif, error)
	GetMany(ctx context.Context, itemIDs []ID) (map[ID]PhotoAssetWithExif, error)
	Upsert(ctx context.Context, asset *PhotoAsset, exif *AssetExif) error
	// CheckHashes looks up existing assets matching any of hashes for ownerID
	// (and optional libraryID). Returns a map of hex-encoded SHA-256 -> ItemID.
	CheckHashes(ctx context.Context, ownerID ID, libraryID *ID, hashes [][]byte) (map[string]ID, error)
	// FindByLivePhotoCID locates a sibling asset in the same library matching
	// cid and mediaType (used to pair Apple Live Photos).
	FindByLivePhotoCID(ctx context.Context, libraryID ID, cid string, mediaType PhotoMediaType) (*PhotoAsset, error)
	// FindLivePhotoFallback locates a sibling asset in the same library with a
	// matching base stem, short video duration (<= 6s) and capture time within
	// 3 seconds when Apple ContentIdentifier was stripped.
	FindLivePhotoFallback(ctx context.Context, libraryID ID, stem string, mediaType PhotoMediaType, takenAt time.Time) (*PhotoAsset, error)
	// FindAutoStackSiblings locates assets in the same owner & library sharing
	// an AutoStackID (Apple BurstUUID / camera burst group).
	FindAutoStackSiblings(ctx context.Context, ownerID, libraryID ID, autoStackID string) ([]PhotoAsset, error)
	// UpdateMeta updates mutable asset/EXIF fields for itemIDs in bulk.
	UpdateMeta(ctx context.Context, itemIDs []ID, patch PhotoMetaPatch) error
	SetEdits(ctx context.Context, itemID ID, edits []AssetEdit) error
	ListEdits(ctx context.Context, itemID ID) ([]AssetEdit, error)
	SetTrashed(ctx context.Context, itemIDs []ID, trashedAt *time.Time) error
	ListExpiredTrashed(ctx context.Context, before time.Time) ([]PhotoAsset, error)
	PurgeTrashedBefore(ctx context.Context, before time.Time) ([]ID, error)
	Delete(ctx context.Context, itemIDs ...ID) error

	GetTimeBuckets(ctx context.Context, q TimeBucketQuery, viewerID ID) ([]TimeBucketSummary, error)
	GetTimeBucket(ctx context.Context, month int, q TimeBucketQuery, viewerID ID) (TimeBucketAssets, error)
	GetMapClusters(ctx context.Context, q MapClusterQuery, viewerID ID) ([]MapCluster, error)
	Search(ctx context.Context, q PhotoSearchQuery, viewerID ID) (Page[PhotoAssetWithExif], error)
	GetSearchFilters(ctx context.Context, ownerIDs []ID, libraryIDs []ID) (PhotoSearchFilters, error)
	// StorageStats aggregates exact total photo/video counts and byte sizes
	// across all visibilities (including archive, locked, trashed and hidden
	// Live Photo companions) via SQL GROUP BY.
	StorageStats(ctx context.Context, ownerIDs []ID) (PhotoStorageStats, error)
	// ListPlaces aggregates cities/states/countries with photo counts and cover thumbnails.
	ListPlaces(ctx context.Context, ownerIDs []ID, libraryIDs []ID) ([]PhotoPlaceSummary, error)
	// CalendarHeatmap returns daily photo/video counts between after and before.
	CalendarHeatmap(ctx context.Context, ownerID ID, after, before time.Time) ([]CalendarHeatmapDay, error)

	// Stacks.
	GetStack(ctx context.Context, stackID ID) (PhotoStack, []PhotoAssetWithExif, error)
	ListStacks(ctx context.Context, ownerID ID) ([]PhotoStack, error)
	CreateStack(ctx context.Context, stack *PhotoStack, itemIDs []ID) error
	UpdateStackPrimary(ctx context.Context, stackID, primaryItemID ID) error
	RemoveAssetFromStack(ctx context.Context, stackID, itemID ID) error
	DeleteStack(ctx context.Context, stackID ID) error

	// Duplicates.
	SetDuplicateGroup(ctx context.Context, groupID *ID, itemIDs []ID) error
	DismissDuplicateGroup(ctx context.Context, ownerID, groupID ID) error
	ListDuplicates(ctx context.Context, ownerID ID) ([]PhotoDuplicateGroup, error)
	ListPHashes(ctx context.Context, ownerID ID) ([]PhotoPHashRow, error)

	// OCR, embeddings & arbitrary KV metadata.
	ReplaceOcr(ctx context.Context, itemID ID, entries []AssetOcr) error
	ListOcr(ctx context.Context, itemID ID) ([]AssetOcr, error)
	UpsertEmbedding(ctx context.Context, emb *PhotoEmbedding) error
	ListEmbeddings(ctx context.Context, model string) ([]PhotoEmbedding, error)
	ListMetadata(ctx context.Context, itemID ID) ([]PhotoAssetMetadata, error)
	SetMetadata(ctx context.Context, m *PhotoAssetMetadata) error
	DeleteMetadata(ctx context.Context, itemID ID, key string) error
}

// PhotoMetaPatch specifies partial updates for PhotoAssetRepository.UpdateMeta.
type PhotoMetaPatch struct {
	TakenAt            *time.Time
	LocalOffsetMinutes *int
	TimeZone           *string
	Description        *string
	Rating             *int
	Latitude           *float64
	Longitude          *float64
	Geohash            *string
	Country            *string
	State              *string
	City               *string
	Width              *int
	Height             *int
	Visibility         *PhotoVisibility
	LivePhotoVideoID   *ID
	ClearLivePhoto     bool
	Tags               []string
	SetTags            bool
	LockFields         []string
	IsOffline          *bool
	DismissedDuplicate *bool
}

// PhotoPHashRow is a compact projection for perceptual duplicate detection.
type PhotoPHashRow struct {
	ItemID   ID
	PHash    uint64
	FileSize int64
}

// PhotoAlbumRepository stores virtual albums, memberships, asset links and
// collaborative likes/comments.
type PhotoAlbumRepository interface {
	Get(ctx context.Context, albumID ID) (PhotoAlbum, error)
	// ListForUser lists albums owned by userID or shared with userID (including
	// auto_home albums when homeMemberIDs is populated).
	ListForUser(ctx context.Context, userID ID, homeMemberIDs []ID) ([]PhotoAlbum, error)
	Create(ctx context.Context, album *PhotoAlbum) error
	Update(ctx context.Context, album *PhotoAlbum) error
	Delete(ctx context.Context, albumID ID) error
	AddAssets(ctx context.Context, albumID, addedBy ID, itemIDs []ID) (int, error)
	RemoveAssets(ctx context.Context, albumID ID, itemIDs []ID) error
	ReorderAssets(ctx context.Context, albumID ID, orderedItemIDs []ID) error
	ListAssetIDs(ctx context.Context, albumID ID) ([]ID, error)
	ListAlbumsForAsset(ctx context.Context, itemID ID) ([]PhotoAlbum, error)

	ListMembers(ctx context.Context, albumID ID) ([]PhotoAlbumMember, error)
	UpsertMembers(ctx context.Context, albumID ID, members []PhotoAlbumMember) error
	RemoveMember(ctx context.Context, albumID, userID ID) error

	GetActivity(ctx context.Context, activityID ID) (PhotoActivity, error)
	ListActivities(ctx context.Context, albumID ID, itemID *ID) ([]PhotoActivity, error)
	AddActivity(ctx context.Context, act *PhotoActivity) error
	DeleteActivity(ctx context.Context, activityID ID) error
}

// PhotoPersonRepository stores photo people and detected/manual faces.
type PhotoPersonRepository interface {
	Get(ctx context.Context, personID ID) (PhotoPerson, error)
	List(ctx context.Context, ownerID ID, includeHidden bool) ([]PhotoPerson, error)
	Create(ctx context.Context, p *PhotoPerson) error
	Update(ctx context.Context, p *PhotoPerson) error
	Delete(ctx context.Context, personID ID) error
	Merge(ctx context.Context, targetID ID, sourceIDs []ID) error

	GetFace(ctx context.Context, faceID ID) (PhotoFace, error)
	ListFacesForAsset(ctx context.Context, itemID ID) ([]PhotoFace, error)
	ListFacesForPerson(ctx context.Context, personID ID) ([]PhotoFace, error)
	ListAllFaces(ctx context.Context, ownerID ID) ([]PhotoFace, error)
	UpsertFace(ctx context.Context, face *PhotoFace) error
	ReassignFaces(ctx context.Context, faceIDs []ID, personID *ID) error
	DeleteFace(ctx context.Context, faceID ID) error
}

// PhotoShareRepository stores partner timeline shares and external share links.
type PhotoShareRepository interface {
	ListPartners(ctx context.Context, userID ID) ([]PhotoPartner, error)
	UpsertPartner(ctx context.Context, p *PhotoPartner) error
	// UpdatePartnerTimeline updates InTimeline on an existing partner share
	// from sharedByID to sharedWithID; returns ErrNotFound if no share exists.
	UpdatePartnerTimeline(ctx context.Context, sharedByID, sharedWithID ID, inTimeline bool) (PhotoPartner, error)
	DeletePartner(ctx context.Context, sharedByID, sharedWithID ID) error

	GetSharedLink(ctx context.Context, id ID) (SharedLink, error)
	GetSharedLinkByTokenHash(ctx context.Context, tokenHash string) (SharedLink, error)
	GetSharedLinkBySlug(ctx context.Context, slug string) (SharedLink, error)
	ListSharedLinks(ctx context.Context, ownerID ID) ([]SharedLink, error)
	CreateSharedLink(ctx context.Context, link *SharedLink) error
	UpdateSharedLink(ctx context.Context, link *SharedLink) error
	DeleteSharedLink(ctx context.Context, id ID) error
}

// PhotoMemoryRepository stores curated memories.
type PhotoMemoryRepository interface {
	Get(ctx context.Context, id ID) (PhotoMemory, error)
	List(ctx context.Context, ownerID ID, activeAt *time.Time) ([]PhotoMemory, error)
	Create(ctx context.Context, m *PhotoMemory) error
	Update(ctx context.Context, m *PhotoMemory) error
	Delete(ctx context.Context, id ID) error
}

// PhotoSyncRepository tracks monotonic sync cursors, tombstones and incremental
// delta feeds for mobile/desktop offline sync.
type PhotoSyncRepository interface {
	GetCursors(ctx context.Context, sessionID ID) ([]PhotoSyncCursor, error)
	AckCursors(ctx context.Context, sessionID ID, cursors []PhotoSyncCursor) error
	ListDelta(ctx context.Context, viewerID ID, partnerOwnerIDs []ID, afterSeq map[PhotoSyncEntity]int64, limit int) ([]PhotoDeltaEvent, error)
	PurgeTombstonesBefore(ctx context.Context, before time.Time) error
}

// PhotoTagRepository manages hierarchical tags and tag-asset links.
type PhotoTagRepository interface {
	List(ctx context.Context, ownerID ID) ([]PhotoTag, error)
	Get(ctx context.Context, tagID ID) (PhotoTag, error)
	// UpsertByValue ensures the full hierarchy for value (e.g. "Travel/Japan/Tokyo")
	// exists for ownerID and returns the leaf tag.
	UpsertByValue(ctx context.Context, ownerID ID, value, color string) (PhotoTag, error)
	Update(ctx context.Context, tag *PhotoTag) error
	Delete(ctx context.Context, tagID ID) error
	TagAssets(ctx context.Context, tagID ID, itemIDs []ID) (int, error)
	UntagAssets(ctx context.Context, tagID ID, itemIDs []ID) (int, error)
	ListTagsForAsset(ctx context.Context, itemID ID) ([]PhotoTag, error)
	ListAssetIDsForTag(ctx context.Context, ownerID, tagID ID, includeDescendants bool) ([]ID, error)
}

// PhotoExtrasRepository stores persistent upload sessions, per-user photo
// settings/quotas, automation workflows, integrity audit reports, storage
// template moves, and family person/cluster sharing records.
type PhotoExtrasRepository interface {
	// Resumable upload sessions.
	PutUploadSession(ctx context.Context, s *PhotoUploadSession) error
	GetUploadSession(ctx context.Context, id string) (PhotoUploadSession, error)
	FindUploadSession(ctx context.Context, userID ID, expectedSHA, deviceAssetID string) (*PhotoUploadSession, error)
	DeleteUploadSession(ctx context.Context, id string) error
	DeleteStaleUploadSessions(ctx context.Context, olderThan time.Time) ([]PhotoUploadSession, error)

	// Per-user photo settings & quota.
	GetUserSettings(ctx context.Context, userID ID) (PhotoUserSettings, error)
	PutUserSettings(ctx context.Context, s *PhotoUserSettings) error

	// Server-wide administrator Photos system configuration.
	GetSystemConfig(ctx context.Context) (PhotoSystemConfig, error)
	PutSystemConfig(ctx context.Context, cfg *PhotoSystemConfig) error

	// Automation workflows.
	ListWorkflows(ctx context.Context, ownerID ID) ([]PhotoWorkflow, error)
	GetWorkflow(ctx context.Context, id ID) (PhotoWorkflow, error)
	CreateWorkflow(ctx context.Context, wf *PhotoWorkflow) error
	UpdateWorkflow(ctx context.Context, wf *PhotoWorkflow) error
	DeleteWorkflow(ctx context.Context, id ID) error
	AddWorkflowLog(ctx context.Context, log *PhotoWorkflowLog) error
	ListWorkflowLogs(ctx context.Context, workflowID ID, limit int) ([]PhotoWorkflowLog, error)

	// Integrity reports & storage moves.
	ReplaceIntegrityReports(ctx context.Context, kind string, reports []PhotoIntegrityReport) error
	ListIntegrityReports(ctx context.Context, kind string, includeResolved bool, limit, offset int) ([]PhotoIntegrityReport, int, error)
	GetIntegrityReport(ctx context.Context, id ID) (PhotoIntegrityReport, error)
	MarkIntegrityResolved(ctx context.Context, ids ...ID) error
	RecordStorageMove(ctx context.Context, mv *PhotoStorageMove) error
	ListStorageMoves(ctx context.Context, limit int) ([]PhotoStorageMove, error)

	// Per-person sharing & family face cluster groups.
	SharePerson(ctx context.Context, personID, sharedWithUserID ID) error
	UnsharePerson(ctx context.Context, personID, sharedWithUserID ID) error
	ListSharedPeopleForUser(ctx context.Context, userID ID) ([]ID, error)
	ListClusterGroups(ctx context.Context, userID ID) ([]PhotoClusterGroup, map[ID][]PhotoClusterGroupMember, error)
	CreateClusterGroup(ctx context.Context, g *PhotoClusterGroup) error
	UpsertClusterGroupMember(ctx context.Context, m *PhotoClusterGroupMember) error
	JoinClusterGroup(ctx context.Context, groupID, userID ID) error
	RemoveClusterGroupMember(ctx context.Context, groupID, userID ID) error
}
