package core

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// PhotoMediaType classifies a photo-space asset as a still image or home video.
type PhotoMediaType string

const (
	PhotoMediaImage PhotoMediaType = "image"
	PhotoMediaVideo PhotoMediaType = "video"
)

// Valid reports whether t is a known PhotoMediaType.
func (t PhotoMediaType) Valid() bool {
	return t == PhotoMediaImage || t == PhotoMediaVideo
}

// PhotoVisibility controls where a photo asset appears.
type PhotoVisibility string

const (
	PhotoVisibilityTimeline PhotoVisibility = "timeline"
	PhotoVisibilityArchive  PhotoVisibility = "archive"
	PhotoVisibilityHidden   PhotoVisibility = "hidden"
	PhotoVisibilityLocked   PhotoVisibility = "locked"
)

// PhotoVisibilities lists every visibility value.
var PhotoVisibilities = []PhotoVisibility{
	PhotoVisibilityTimeline,
	PhotoVisibilityArchive,
	PhotoVisibilityHidden,
	PhotoVisibilityLocked,
}

// Valid reports whether v is a known PhotoVisibility.
func (v PhotoVisibility) Valid() bool {
	return slices.Contains(PhotoVisibilities, v)
}

// PhotoEditAction identifies a non-destructive image edit step.
type PhotoEditAction string

const (
	PhotoEditCrop   PhotoEditAction = "crop"
	PhotoEditRotate PhotoEditAction = "rotate"
	PhotoEditMirror PhotoEditAction = "mirror"
)

// PhotoMirrorAxis identifies the axis for a mirror edit.
type PhotoMirrorAxis string

const (
	PhotoMirrorHorizontal PhotoMirrorAxis = "horizontal"
	PhotoMirrorVertical   PhotoMirrorAxis = "vertical"
)

// PhotoStackKind classifies how assets were grouped into a stack.
type PhotoStackKind string

const (
	PhotoStackManual  PhotoStackKind = "manual"
	PhotoStackBurst   PhotoStackKind = "burst"
	PhotoStackRawJPEG PhotoStackKind = "raw_jpeg"
)

// PhotoAlbumSort controls asset ordering within a virtual photo album.
type PhotoAlbumSort string

const (
	PhotoAlbumSortTakenDesc PhotoAlbumSort = "taken_desc"
	PhotoAlbumSortTakenAsc  PhotoAlbumSort = "taken_asc"
	PhotoAlbumSortCustom    PhotoAlbumSort = "custom"
)

// PhotoAlbumRole defines a member's permission in a shared photo album.
type PhotoAlbumRole string

const (
	PhotoAlbumRoleOwner  PhotoAlbumRole = "owner"
	PhotoAlbumRoleEditor PhotoAlbumRole = "editor"
	PhotoAlbumRoleViewer PhotoAlbumRole = "viewer"
)

// PhotoActivityKind identifies a social activity entry in a photo album.
type PhotoActivityKind string

const (
	PhotoActivityLike    PhotoActivityKind = "like"
	PhotoActivityComment PhotoActivityKind = "comment"
)

// SharedLinkKind classifies what a public photo share link exposes.
type SharedLinkKind string

const (
	SharedLinkAlbum     SharedLinkKind = "album"
	SharedLinkSelection SharedLinkKind = "selection"
)

// PhotoFaceSource distinguishes ML-detected faces from manually drawn boxes.
type PhotoFaceSource string

const (
	PhotoFaceSourceML     PhotoFaceSource = "ml"
	PhotoFaceSourceManual PhotoFaceSource = "manual"
)

// PhotoMemoryKind classifies a curated memory story.
type PhotoMemoryKind string

const (
	PhotoMemoryOnThisDay    PhotoMemoryKind = "on_this_day"
	PhotoMemoryBirthday     PhotoMemoryKind = "birthday"
	PhotoMemoryTrip         PhotoMemoryKind = "trip"
	PhotoMemoryYearInReview PhotoMemoryKind = "year_in_review"
	PhotoMemoryCustom       PhotoMemoryKind = "custom"
)

// PhotoSyncEntity names an entity stream tracked by PhotoSyncCursor.
type PhotoSyncEntity string

const (
	PhotoSyncAssets       PhotoSyncEntity = "assets"
	PhotoSyncExif         PhotoSyncEntity = "exif"
	PhotoSyncEdits        PhotoSyncEntity = "edits"
	PhotoSyncStacks       PhotoSyncEntity = "stacks"
	PhotoSyncAlbums       PhotoSyncEntity = "albums"
	PhotoSyncAlbumAssets  PhotoSyncEntity = "album_assets"
	PhotoSyncAlbumMembers PhotoSyncEntity = "album_members"
	PhotoSyncPartners     PhotoSyncEntity = "partners"
	PhotoSyncPeople       PhotoSyncEntity = "people"
	PhotoSyncFaces        PhotoSyncEntity = "faces"
	PhotoSyncMemories     PhotoSyncEntity = "memories"
	PhotoSyncOcr          PhotoSyncEntity = "ocr"
	PhotoSyncTags         PhotoSyncEntity = "tags"
	PhotoSyncMetadata     PhotoSyncEntity = "metadata"
)

// DefaultPhotoStorageTemplate is the default human-readable path template for
// managed upload libraries.
const DefaultPhotoStorageTemplate = "{{y}}/{{y}}-{{MM}}/{{filename}}"

// PhotoTimelineFlags is a compact bitmask packed per asset in columnar time
// buckets.
const (
	PhotoFlagVideo uint32 = 1 << iota
	PhotoFlagFavorite
	PhotoFlagLivePhoto
	PhotoFlagMotionPhoto
	PhotoFlagHDR
	PhotoFlag360
	PhotoFlagEdited
	PhotoFlagStacked
	PhotoFlagTrashed
)

// PhotoAsset is the 1:1 photo/home-video domain extension of an Item.
type PhotoAsset struct {
	ItemID             ID
	LibraryID          ID
	OwnerID            ID
	MediaType          PhotoMediaType
	OriginalFileName   string
	TakenAt            time.Time
	LocalOffsetMinutes int
	// LocalTakenDate is YYYYMMDD in the photographer's local timezone.
	LocalTakenDate int
	// TakenMonth is YYYYMM in the photographer's local timezone.
	TakenMonth         int
	Width              int
	Height             int
	AspectRatio        float64
	DurationMs         int
	FileSize           int64
	ContentHash        []byte
	PHash              uint64
	Thumbhash          []byte
	Palette            []string
	Visibility         PhotoVisibility
	LivePhotoVideoID   *ID
	MotionOffset       int64
	MotionLength       int64
	StackID            *ID
	DuplicateGroupID   *ID
	DeviceID           string
	DeviceAssetID      string
	IsEdited           bool
	IsOffline          bool
	DismissedDuplicate bool
	TrashedAt          *time.Time
	UpdateSeq          int64
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Validate checks PhotoAsset invariants.
func (a *PhotoAsset) Validate() error {
	switch {
	case a.ItemID.IsZero():
		return fmt.Errorf("%w: photo asset item ID is required", ErrInvalid)
	case !a.MediaType.Valid():
		return fmt.Errorf("%w: invalid photo media type %q", ErrInvalid, a.MediaType)
	case a.Visibility != "" && !a.Visibility.Valid():
		return fmt.Errorf("%w: invalid photo visibility %q", ErrInvalid, a.Visibility)
	case a.Width < 0 || a.Height < 0:
		return fmt.Errorf("%w: negative photo dimensions", ErrInvalid)
	case a.MotionOffset < 0 || a.MotionLength < 0:
		return fmt.Errorf("%w: negative motion photo byte range", ErrInvalid)
	}
	return nil
}

// AssetExif holds camera, exposure, GPS, offline reverse-geocoded location and
// user-editable metadata for a PhotoAsset.
type AssetExif struct {
	ItemID             ID
	Make               string
	Model              string
	LensModel          string
	FocalLength        *float64
	FNumber            *float64
	ExposureTime       string
	ISO                *int
	Orientation        int
	Colorspace         string
	ProfileDescription string
	IsHDR              bool
	ProjectionType     string
	TimeZone           string
	FPS                *float64
	BitsPerSample      *int
	Latitude           *float64
	Longitude          *float64
	Geohash            string
	Country            string
	State              string
	City               string
	LivePhotoCID       string
	AutoStackID        string
	Description        string
	Rating             *int
	Tags               []string
	LockedFields       []string
	UpdateSeq          int64
	UpdatedAt          time.Time
}

// AssetEdit represents one non-destructive edit step applied in Sequence order.
type AssetEdit struct {
	ID        ID
	ItemID    ID
	Sequence  int
	Action    PhotoEditAction
	CropX     int
	CropY     int
	CropW     int
	CropH     int
	Angle     int
	Axis      PhotoMirrorAxis
	UpdateSeq int64
	UpdatedAt time.Time
}

// PhotoStack groups burst shots, RAW+JPEG pairs or manually grouped variants.
type PhotoStack struct {
	ID            ID
	OwnerID       ID
	PrimaryItemID ID
	Kind          PhotoStackKind
	AssetCount    int
	UpdateSeq     int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// PhotoAlbum is a curated virtual album decoupled from disk folders.
type PhotoAlbum struct {
	ID              ID
	OwnerID         ID
	Name            string
	Description     string
	CoverItemID     *ID
	SortOrder       PhotoAlbumSort
	Pinned          bool
	ActivityEnabled bool
	IsSmart         bool
	SmartRuleJSON   string
	AutoHome        bool
	StartDate       *time.Time
	EndDate         *time.Time
	AssetCount      int
	UpdateSeq       int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Validate checks PhotoAlbum invariants.
func (a *PhotoAlbum) Validate() error {
	if strings.TrimSpace(a.Name) == "" {
		return fmt.Errorf("%w: album name is required", ErrInvalid)
	}
	if a.OwnerID.IsZero() {
		return fmt.Errorf("%w: album owner is required", ErrInvalid)
	}
	if a.SortOrder != "" && a.SortOrder != PhotoAlbumSortTakenDesc && a.SortOrder != PhotoAlbumSortTakenAsc && a.SortOrder != PhotoAlbumSortCustom {
		return fmt.Errorf("%w: invalid album sort order %q", ErrInvalid, a.SortOrder)
	}
	return nil
}

// PhotoAlbumAsset links a PhotoAsset into a PhotoAlbum.
type PhotoAlbumAsset struct {
	AlbumID       ID
	ItemID        ID
	AddedByUserID ID
	Position      int
	AddedAt       time.Time
	UpdateSeq     int64
}

// PhotoAlbumMember grants a user access to a PhotoAlbum.
type PhotoAlbumMember struct {
	AlbumID   ID
	UserID    ID
	Role      PhotoAlbumRole
	CreatedAt time.Time
	UpdateSeq int64
}

// PhotoActivity records a like or comment on a PhotoAlbum or a specific photo
// inside it.
type PhotoActivity struct {
	ID        ID
	AlbumID   ID
	ItemID    *ID
	UserID    ID
	Kind      PhotoActivityKind
	Comment   string
	CreatedAt time.Time
}

// PhotoPartner grants one user read access to another user's photo timeline.
type PhotoPartner struct {
	SharedByID   ID
	SharedWithID ID
	InTimeline   bool
	CreatedAt    time.Time
	UpdateSeq    int64
}

// SharedLink is an external public or password-protected link to an album or
// selection of photo assets.
type SharedLink struct {
	ID                ID
	OwnerID           ID
	TokenHash         string
	Slug              string
	Kind              SharedLinkKind
	AlbumID           *ID
	ItemIDs           []ID
	Title             string
	Description       string
	PasswordHash      string
	ExpiresAt         *time.Time
	AllowDownload     bool
	ShowExif          bool
	AllowUpload       bool
	UploadTargetAlbum *ID
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// PhotoPerson represents a clustered person or pet in a user's photo library,
// kept separate from film/music Person credits.
type PhotoPerson struct {
	ID           ID
	OwnerID      ID
	Name         string
	BirthDate    *time.Time
	CoverFaceID  *ID
	LinkedUserID *ID
	Hidden       bool
	Favorite     bool
	IsPet        bool
	AssetCount   int
	UpdateSeq    int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// PhotoFace is a normalized bounding box (0..1) of a face in a PhotoAsset.
type PhotoFace struct {
	ID        ID
	ItemID    ID
	PersonID  *ID
	X1, Y1    float32
	X2, Y2    float32
	Source    PhotoFaceSource
	Score     float32
	Hidden    bool
	Embedding []byte
	UpdateSeq int64
	UpdatedAt time.Time
}

// AssetOcr is a recognized text quad (normalized 0..1 coordinates) on an asset.
type AssetOcr struct {
	ID        ID
	ItemID    ID
	X1, Y1    float32
	X2, Y2    float32
	X3, Y3    float32
	X4, Y4    float32
	Text      string
	BoxScore  float32
	TextScore float32
	UpdateSeq int64
	UpdatedAt time.Time
}

// PhotoEmbedding stores a compact visual/semantic embedding for an asset.
type PhotoEmbedding struct {
	ItemID    ID
	Model     string
	Dim       int
	Scale     float32
	Quantized []byte
	UpdatedAt time.Time
}

// PhotoMemory is a curated story shown above the photo timeline.
type PhotoMemory struct {
	ID         ID
	OwnerID    ID
	Kind       PhotoMemoryKind
	Title      string
	Subtitle   string
	MemoryDate time.Time
	ShowAt     *time.Time
	HideAt     *time.Time
	Seen       bool
	Saved      bool
	ItemIDs    []ID
	UpdateSeq  int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// PhotoSyncCursor records the last acknowledged sequence number per session
// and entity stream.
type PhotoSyncCursor struct {
	SessionID ID
	Entity    PhotoSyncEntity
	LastSeq   int64
	UpdatedAt time.Time
}

// PhotoTombstone records a deleted entity's sequence number so incremental sync
// clients remove deleted rows cleanly on both SQLite and PostgreSQL.
type PhotoTombstone struct {
	Seq       int64
	OwnerID   ID
	Entity    PhotoSyncEntity
	EntityID  string
	DeletedAt time.Time
}

// PhotoAssetWithExif bundles a PhotoAsset with its optional EXIF and edits.
type PhotoAssetWithExif struct {
	Asset PhotoAsset
	Exif  *AssetExif
	Edits []AssetEdit
	// Favorite reflects the caller's UserData.Favorite flag.
	Favorite bool
}

// TimeBucketQuery filters columnar timeline queries.
type TimeBucketQuery struct {
	OwnerIDs    []ID
	LibraryIDs  []ID
	AlbumID     *ID
	PersonID    *ID
	TakenMonth  *int
	TakenAfter  *time.Time
	TakenBefore *time.Time
	MediaType   PhotoMediaType
	Visibility  PhotoVisibility
	Favorite    *bool
	Trashed     bool
	WithStacks  bool
	OrderAsc    bool
	// Optional bounding box filter (west, south, east, north).
	HasBBox                  bool
	West, South, East, North float64
}

// TimeBucketSummary gives the asset count for one YYYYMM bucket.
type TimeBucketSummary struct {
	Month int
	Count int
}

// TimeBucketAssets holds columnar Structure-of-Arrays timeline data for one
// month bucket.
type TimeBucketAssets struct {
	Month              int
	ItemIDs            []ID
	OwnerIDs           []ID
	Ratios             []float32
	Thumbhashes        [][]byte
	LocalTakenUnix     []int64
	LocalOffsetMinutes []int32
	Flags              []uint32
	DurationMs         []int32
	StackIDs           []ID
	StackCounts        []int32
	LivePhotoVideoIDs  []ID
	Cities             []string
	Countries          []string
	Latitudes          []float64
	Longitudes         []float64
	HasCoords          []bool
}

// MapClusterQuery queries clustered GPS markers within a viewport.
type MapClusterQuery struct {
	OwnerIDs        []ID
	LibraryIDs      []ID
	ExtraItemIDs    []ID // additional readable asset IDs (e.g. from shared albums)
	IncludeArchived bool
	West            float64
	South           float64
	East            float64
	North           float64
	Precision       int // geohash prefix length (1..8)
	After           *time.Time
	Before          *time.Time
	Favorite        *bool
}

// MapCluster represents a clustered map marker.
type MapCluster struct {
	Geohash     string
	Latitude    float64
	Longitude   float64
	Count       int
	CoverItemID ID
	Thumbhash   []byte
	City        string
	Country     string
}

// PhotoSearchQuery filters rich structured/text/OCR/semantic photo searches.
type PhotoSearchQuery struct {
	OwnerIDs        []ID
	LibraryIDs      []ID
	Query           string
	CandidateIDs    []ID // optional ordered semantic vector hits from plugins/photo-analysis
	MediaType       PhotoMediaType
	Visibility      PhotoVisibility
	PersonIDs       []ID
	AlbumID         *ID
	TagID           *ID
	Make            string
	Model           string
	LensModel       string
	Country         string
	State           string
	City            string
	GeohashPrefix   string
	Tag             string
	TakenAfter      *time.Time
	TakenBefore     *time.Time
	Favorite        *bool
	HasLocation     *bool
	WithoutLocation bool
	NotInAlbum      bool
	IsLivePhoto     *bool
	IsMotionPhoto   *bool
	IsHDR           *bool
	Is360           *bool
	IsOffline       *bool
	MinRating       *int
	MinFileSize     int64
	Trashed         bool
	OrderBy         string // "taken_at" (default), "created_at", "file_size"
	OrderAsc        bool
	Limit           int
	Offset          int
	// Optional map viewport bounding box filter (G-04).
	HasBBox                  bool
	West, South, East, North float64
	IncludeArchived          bool
	ExtraItemIDs             []ID
}

// PhotoTag represents a first-class hierarchical tag (e.g. "Travel/Japan/Tokyo")
// owned by a user, supporting color, nested path rename cascade and XMP sync.
type PhotoTag struct {
	ID         ID
	OwnerID    ID
	Name       string
	Value      string
	ParentID   *ID
	Color      string
	AssetCount int
	UpdateSeq  int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// NormalizePhotoTagValue normalizes a slash-delimited hierarchical tag value
// (" Travel / Japan / Tokyo " -> "Travel/Japan/Tokyo").
func NormalizePhotoTagValue(raw string) string {
	parts := strings.Split(strings.ReplaceAll(raw, "|", "/"), "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			clean = append(clean, s)
		}
	}
	return strings.Join(clean, "/")
}

// PhotoUploadSession persists an in-progress IETF resumable upload session so
// chunked uploads survive server restarts.
type PhotoUploadSession struct {
	ID                 string
	UserID             ID
	LibraryID          ID
	TempPath           string
	Filename           string
	ContentType        string
	ExpectedSHA256     string
	DeviceID           string
	DeviceAssetID      string
	TakenAt            time.Time
	LocalOffsetMinutes int
	LivePhotoVideoID   *ID
	IsLivePhotoMotion  bool
	AlbumID            *ID
	ExpectedLength     int64
	Offset             int64
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// PhotoUserSettings holds per-user Photos preferences, storage quota and
// storage template label.
type PhotoUserSettings struct {
	UserID                  ID
	QuotaBytes              int64 // 0 = unlimited
	StorageLabel            string
	MemoriesEnabled         bool
	MemorySlideMs           int
	ArchiveSplitMB          int
	IncludeMotionInDownload bool
	HoverPlayLive           bool
	ShowOriginalInLightbox  bool
	ConfirmPermanentDelete  bool
	PeopleMinFaces          int
	UpdatedAt               time.Time
}

// DefaultPhotoUserSettings returns sensible defaults for userID.
func DefaultPhotoUserSettings(userID ID) PhotoUserSettings {
	return PhotoUserSettings{
		UserID:                  userID,
		MemoriesEnabled:         true,
		MemorySlideMs:           5000,
		ArchiveSplitMB:          4096,
		IncludeMotionInDownload: true,
		HoverPlayLive:           true,
		ShowOriginalInLightbox:  false,
		ConfirmPermanentDelete:  true,
		PeopleMinFaces:          3,
	}
}

// PhotoAssetMetadata stores an arbitrary per-asset JSON key-value entry.
type PhotoAssetMetadata struct {
	ItemID    ID
	Key       string
	ValueJSON string
	UpdateSeq int64
	UpdatedAt time.Time
}

// PhotoWorkflow defines a user-configured rule-based automation triggered by
// photo lifecycle events (asset_create, asset_tag, asset_favorite, manual).
type PhotoWorkflow struct {
	ID          ID
	OwnerID     ID
	Name        string
	Description string
	Enabled     bool
	Trigger     string // "asset_create", "asset_tag", "asset_favorite", "manual"
	FiltersJSON string
	ActionsJSON string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// PhotoWorkflowLog records one execution of a PhotoWorkflow against an asset.
type PhotoWorkflowLog struct {
	ID         ID
	WorkflowID ID
	ItemID     ID
	Status     string // "ok", "error"
	Message    string
	CreatedAt  time.Time
}

// PhotoIntegrityReport records an untracked, missing or checksum-mismatched
// file found during a storage integrity audit.
type PhotoIntegrityReport struct {
	ID           ID
	Kind         string // "untracked", "missing", "checksum_mismatch"
	LibraryID    ID
	ItemID       *ID
	Path         string
	ExpectedHash string
	ActualHash   string
	FileSize     int64
	Resolved     bool
	CreatedAt    time.Time
}

// PhotoStorageMove records one file move performed by StorageTemplateMigration.
type PhotoStorageMove struct {
	ID        ID
	ItemID    ID
	OldPath   string
	NewPath   string
	Status    string // "pending", "done", "failed"
	CreatedAt time.Time
}

// PhotoPersonShare grants another user read access to a specific PhotoPerson.
type PhotoPersonShare struct {
	PersonID         ID
	SharedWithUserID ID
	CreatedAt        time.Time
}

// PhotoClusterGroup allows family members to opt into shared face clustering.
type PhotoClusterGroup struct {
	ID        ID
	Name      string
	OwnerID   ID
	CreatedAt time.Time
}

// PhotoClusterGroupMember tracks a user's membership in a PhotoClusterGroup.
type PhotoClusterGroupMember struct {
	GroupID   ID
	UserID    ID
	Status    string // "active", "invited"
	CreatedAt time.Time
}

// PhotoPlaceSummary aggregates photo counts and a cover thumbnail per city.
type PhotoPlaceSummary struct {
	City        string
	State       string
	Country     string
	Count       int
	CoverItemID ID
	Thumbhash   []byte
}

// CalendarHeatmapDay holds the photo/video count for a single YYYY-MM-DD day.
type CalendarHeatmapDay struct {
	Date  string
	Count int
}

// PhotoStorageStats holds exact per-owner counts and total disk bytes across
// every visibility state (including Archive, Locked Vault, Trash and Hidden
// Live Photo companion videos).
type PhotoStorageStats struct {
	PhotoCount int64
	VideoCount int64
	PhotoBytes int64
	VideoBytes int64
}

// PhotoSearchFilters lists distinct facet values available to filter by.
type PhotoSearchFilters struct {
	Makes     []string
	Models    []string
	Lenses    []string
	Countries []string
	Cities    []string
	Years     []int
}

// PhotoDuplicateGroup groups visually or content-duplicate assets.
type PhotoDuplicateGroup struct {
	GroupID       ID
	Assets        []PhotoAssetWithExif
	SuggestedKeep *ID
}

// PhotoSystemConfig holds server-wide administrator settings for Photos & Home
// Videos (image processing, video transcoding/HLS, ML vision models/thresholds,
// trash retention, and map tile styling).
type PhotoSystemConfig struct {
	// Image processing tiers.
	ThumbnailSize   int  `json:"thumbnail_size"`
	PreviewSize     int  `json:"preview_size"`
	FullsizeSize    int  `json:"fullsize_size"`
	ImageQuality    int  `json:"image_quality"`
	ExtractRawEmbed bool `json:"extract_raw_embed"`
	// Video transcoding & adaptive HLS.
	VideoCodec         string `json:"video_codec"`          // "h264", "hevc"
	VideoCRF           int    `json:"video_crf"`            // 16..32
	VideoMaxResolution int    `json:"video_max_resolution"` // 480, 720, 1080, 2160
	VideoHWAccel       bool   `json:"video_hwaccel"`
	VideoToneMapping   string `json:"video_tone_mapping"` // "hable", "reinhard", "mobius", "none"
	// Visual intelligence (plugins/photo-analysis).
	MLClipModel        string  `json:"ml_clip_model"`
	MLFaceModel        string  `json:"ml_face_model"`
	MLOcrModel         string  `json:"ml_ocr_model"`
	MLMinFaceScore     float32 `json:"ml_min_face_score"`
	MLMaxFaceDistance  float32 `json:"ml_max_face_distance"`
	MLDefaultMinFaces  int     `json:"ml_default_min_faces"`
	MLClipMinScore     float32 `json:"ml_clip_min_score"`
	MLOcrMaxResolution int     `json:"ml_ocr_max_resolution"`
	MLModelTTLSeconds  int     `json:"ml_model_ttl_seconds"`
	MLPreferHardwareEP bool    `json:"ml_prefer_hardware_ep"`
	// Retention, storage & map.
	TrashRetentionDays     int    `json:"trash_retention_days"`
	DefaultStorageTemplate string `json:"default_storage_template"`
	MapLightTileURL        string `json:"map_light_tile_url"`
	MapDarkTileURL         string `json:"map_dark_tile_url"`
}

// DefaultPhotoSystemConfig returns production-safe defaults for PhotoSystemConfig.
func DefaultPhotoSystemConfig() PhotoSystemConfig {
	return PhotoSystemConfig{
		ThumbnailSize:          250,
		PreviewSize:            1440,
		FullsizeSize:           2560,
		ImageQuality:           82,
		ExtractRawEmbed:        true,
		VideoCodec:             "h264",
		VideoCRF:               23,
		VideoMaxResolution:     1080,
		VideoHWAccel:           true,
		VideoToneMapping:       "hable",
		MLClipModel:            "siglip2-base",
		MLFaceModel:            "buffalo_s",
		MLOcrModel:             "pp-ocrv5-mobile",
		MLMinFaceScore:         0.70,
		MLMaxFaceDistance:      0.50,
		MLDefaultMinFaces:      3,
		MLClipMinScore:         0.18,
		MLOcrMaxResolution:     736,
		MLModelTTLSeconds:      300,
		MLPreferHardwareEP:     true,
		TrashRetentionDays:     30,
		DefaultStorageTemplate: "{{y}}/{{MM}}/{{filename}}",
	}
}

// NormalizePhotoClipModel maps CLIP/SigLIP config aliases (such as "siglip2-base")
// to the canonical model name persisted in photo_embeddings and reported by
// plugins/photo-analysis (e.g. "ViT-B-16-SigLIP2-256").
func NormalizePhotoClipModel(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "siglip2-base", "vit-b-16-siglip2-256":
		return "ViT-B-16-SigLIP2-256"
	case "siglip2-so400m", "vit-so400m-16-siglip2-384":
		return "ViT-SO400M-16-SigLIP2-384"
	case "xlm-roberta-large", "xlm-roberta-large-vit-b-16plus":
		return "XLM-Roberta-Large-Vit-B-16Plus"
	case "nllb-clip", "nllb-clip-base-siglip":
		return "nllb-clip-base-siglip"
	default:
		return strings.TrimSpace(name)
	}
}

// PhotoAssetFile describes one derived/companion file belonging to a photo asset.
type PhotoAssetFile struct {
	Kind       string // "thumb", "preview", "fullsize", "edited_thumb", "edited_preview", "edited_fullsize", "sidecar", "encoded_video"
	Filename   string
	Path       string
	SizeBytes  int64
	ModifiedAt time.Time
}

// PhotoDeltaEvent is one record emitted by PhotoSyncRepository.ListDelta.
type PhotoDeltaEvent struct {
	Seq       int64
	Entity    PhotoSyncEntity
	Deleted   bool
	EntityID  string
	Asset     *PhotoAsset
	Exif      *AssetExif
	Edit      *AssetEdit
	Stack     *PhotoStack
	Album     *PhotoAlbum
	AlbumItem *PhotoAlbumAsset
	Member    *PhotoAlbumMember
	Partner   *PhotoPartner
	Person    *PhotoPerson
	Face      *PhotoFace
	Memory    *PhotoMemory
	Ocr       *AssetOcr
	Tag       *PhotoTag
	Metadata  *PhotoAssetMetadata
}
