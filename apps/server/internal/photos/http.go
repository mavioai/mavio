package photos

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/imaging"
)

// ResolveUser extracts the authenticated user from an HTTP request.
type ResolveUser func(r *http.Request) (auth.Principal, error)

const (
	// maxAuthUploadBytes caps a single authenticated photo/home-video upload chunk (2 GiB).
	maxAuthUploadBytes = 2 << 30
	// maxGuestUploadBytes caps a single public guest upload (256 MiB).
	maxGuestUploadBytes = 256 << 20
)

// SignedMediaHandler serves /photos/media/{id}/{tier} and cropped face
// portraits /photos/media/faces/{face_id}/thumb behind the server's signed
// /_media/{grant}/... verifier.
func (s *Service) SignedMediaHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /photos/media/faces/{face_id}/thumb", s.serveSignedFaceThumb)
	mux.HandleFunc("HEAD /photos/media/faces/{face_id}/thumb", s.serveSignedFaceThumb)
	// G-01: Dynamic adaptive HLS multi-bitrate streaming under the 3-segment signed scope.
	mux.HandleFunc("GET /photos/media/{id}/hls/master.m3u8", s.serveSignedHLSMaster)
	mux.HandleFunc("GET /photos/media/{id}/hls/{variant}/index.m3u8", s.serveSignedHLSVariant)
	mux.HandleFunc("GET /photos/media/{id}/hls/{variant}/{seg}", s.serveSignedHLSSegment)
	// G-15: Derived/companion asset file download (6 segments avoids ServeMux conflict with /faces/{face_id}/thumb).
	mux.HandleFunc("GET /photos/media/{id}/files/{kind}/download", s.serveSignedAssetFile)
	mux.HandleFunc("GET /photos/media/{id}/{tier}", s.serveMedia)
	mux.HandleFunc("HEAD /photos/media/{id}/{tier}", s.serveMedia)
	return mux
}

// MediaHandler is kept as an alias for SignedMediaHandler for signed media
// mounts. Direct Bearer routes MUST use DirectMediaHandler.
func (s *Service) MediaHandler() http.Handler { return s.SignedMediaHandler() }

// DirectMediaHandler serves direct Bearer-authenticated requests to
// /photos/media/{id}/{tier}, enforcing full PhotoAsset ownership, partner /
// shared-album visibility, and X-Mavio-Locked-Token verification for Locked
// Folder assets.
func (s *Service) DirectMediaHandler(resolve ResolveUser) http.Handler {
	mux := http.NewServeMux()
	handler := func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		itemID, err := core.ParseID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "invalid asset id", http.StatusBadRequest)
			return
		}
		entry, err := s.store.PhotoAssets().Get(r.Context(), itemID)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if err := s.CanReadAsset(r.Context(), p.User, &entry.Asset, r.Header.Get("X-Mavio-Locked-Token")); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		tier := r.PathValue("tier")
		stripExif := r.URL.Query().Get("stripExif") == "1" || r.URL.Query().Get("stripExif") == "true"
		s.serveAssetTier(w, r, itemID, tier, stripExif)
	}
	faceHandler := func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		faceID, err := core.ParseID(r.PathValue("face_id"))
		if err != nil {
			http.Error(w, "invalid face id", http.StatusBadRequest)
			return
		}
		face, err := s.store.PhotoPeople().GetFace(r.Context(), faceID)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		entry, err := s.store.PhotoAssets().Get(r.Context(), face.ItemID)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if err := s.CanReadAsset(r.Context(), p.User, &entry.Asset, r.Header.Get("X-Mavio-Locked-Token")); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		s.serveFaceThumb(w, r, faceID)
	}
	authAsset := func(w http.ResponseWriter, r *http.Request) (core.ID, bool) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return core.NilID, false
		}
		itemID, err := core.ParseID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "invalid asset id", http.StatusBadRequest)
			return core.NilID, false
		}
		entry, err := s.store.PhotoAssets().Get(r.Context(), itemID)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return core.NilID, false
		}
		if err := s.CanReadAsset(r.Context(), p.User, &entry.Asset, r.Header.Get("X-Mavio-Locked-Token")); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return core.NilID, false
		}
		return itemID, true
	}
	mux.HandleFunc("GET /photos/media/faces/{face_id}/thumb", faceHandler)
	mux.HandleFunc("HEAD /photos/media/faces/{face_id}/thumb", faceHandler)
	mux.HandleFunc("GET /photos/media/{id}/hls/master.m3u8", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := authAsset(w, r); ok {
			s.handleHLSMaster(w, r, id)
		}
	})
	mux.HandleFunc("GET /photos/media/{id}/hls/{variant}/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := authAsset(w, r); ok {
			s.handleHLSVariantPlaylist(w, r, id, r.PathValue("variant"))
		}
	})
	mux.HandleFunc("GET /photos/media/{id}/hls/{variant}/{seg}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := authAsset(w, r); ok {
			s.handleHLSSegment(w, r, id, r.PathValue("variant"), r.PathValue("seg"))
		}
	})
	mux.HandleFunc("GET /photos/media/{id}/files/{kind}/download", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := authAsset(w, r); ok {
			s.serveAssetFile(w, r, id, r.PathValue("kind"))
		}
	})
	mux.HandleFunc("GET /photos/media/{id}/{tier}", handler)
	mux.HandleFunc("HEAD /photos/media/{id}/{tier}", handler)
	return mux
}

func (s *Service) serveSignedHLSMaster(w http.ResponseWriter, r *http.Request) {
	itemID, err := core.ParseID(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid asset id", http.StatusBadRequest)
		return
	}
	s.handleHLSMaster(w, r, itemID)
}

func (s *Service) serveSignedHLSVariant(w http.ResponseWriter, r *http.Request) {
	itemID, err := core.ParseID(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid asset id", http.StatusBadRequest)
		return
	}
	s.handleHLSVariantPlaylist(w, r, itemID, r.PathValue("variant"))
}

func (s *Service) serveSignedHLSSegment(w http.ResponseWriter, r *http.Request) {
	itemID, err := core.ParseID(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid asset id", http.StatusBadRequest)
		return
	}
	s.handleHLSSegment(w, r, itemID, r.PathValue("variant"), r.PathValue("seg"))
}

func (s *Service) serveSignedAssetFile(w http.ResponseWriter, r *http.Request) {
	itemID, err := core.ParseID(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid asset id", http.StatusBadRequest)
		return
	}
	s.serveAssetFile(w, r, itemID, r.PathValue("kind"))
}

func (s *Service) serveAssetFile(w http.ResponseWriter, r *http.Request, itemID core.ID, kind string) {
	files, err := s.ListAssetFiles(r.Context(), itemID)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	for _, f := range files {
		if f.Kind == kind && f.Path != "" {
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitizeZipName(f.Filename)))
			http.ServeFile(w, r, f.Path)
			return
		}
	}
	http.Error(w, "derived file not found", http.StatusNotFound)
}

func (s *Service) serveSignedFaceThumb(w http.ResponseWriter, r *http.Request) {
	faceID, err := core.ParseID(r.PathValue("face_id"))
	if err != nil {
		http.Error(w, "invalid face id", http.StatusBadRequest)
		return
	}
	s.serveFaceThumb(w, r, faceID)
}

func (s *Service) serveFaceThumb(w http.ResponseWriter, r *http.Request, faceID core.ID) {
	thumbPath, err := s.GetOrRenderFaceThumbnail(r.Context(), faceID)
	if err != nil {
		http.Error(w, "face thumbnail unavailable", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, thumbPath)
}

// UploadAndArchiveHandler serves authenticated IETF resumable uploads
// (OPTIONS/POST /photos/upload, HEAD/GET/PATCH/DELETE /photos/upload/{upload_id},
// PUT /photos/upload/{upload_id}/sidecar), streaming ZIP archive downloads
// (POST /photos/download/archive) and admin integrity CSV export.
func (s *Service) UploadAndArchiveHandler(resolve ResolveUser) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("OPTIONS /photos/upload", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Upload-Draft-Interop-Version", "6")
		w.Header().Set("Upload-Limit", fmt.Sprintf("max-size=%d", maxAuthUploadBytes))
		w.Header().Set("Allow", "OPTIONS, POST")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /photos/upload", func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.handleStartUpload(w, r, p.User, nil, false)
	})
	mux.HandleFunc("HEAD /photos/upload/{upload_id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.handleQueryUpload(w, r, p.User, true)
	})
	mux.HandleFunc("GET /photos/upload/{upload_id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.handleQueryUpload(w, r, p.User, false)
	})
	mux.HandleFunc("PATCH /photos/upload/{upload_id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.handleResumeUpload(w, r, p.User)
	})
	mux.HandleFunc("DELETE /photos/upload/{upload_id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.handleCancelUpload(w, r, p.User)
	})
	mux.HandleFunc("PUT /photos/upload/{upload_id}/sidecar", func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.handleUploadSidecar(w, r, p.User)
	})
	mux.HandleFunc("POST /photos/download/archive", func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.handleDownloadArchive(w, r, p.User)
	})
	mux.HandleFunc("GET /photos/admin/integrity/csv", func(w http.ResponseWriter, r *http.Request) {
		p, err := resolve(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !p.User.IsAdmin() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		data, err := s.ExportIntegrityCSV(r.Context(), r.URL.Query().Get("kind"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="mavio-photo-integrity.csv"`)
		_, _ = w.Write(data)
	})
	return mux
}

// PublicShareHandler serves anonymous / password-verified public shared-link
// media and optional guest uploads under /photos/public/{key}/...
func (s *Service) PublicShareHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /photos/public/{key}/media/{id}/{tier}", s.handlePublicMedia)
	mux.HandleFunc("POST /photos/public/{key}/upload", s.handlePublicUpload)
	return mux
}

func (s *Service) serveMedia(w http.ResponseWriter, r *http.Request) {
	itemID, err := core.ParseID(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid asset id", http.StatusBadRequest)
		return
	}
	tier := r.PathValue("tier")
	stripExif := r.URL.Query().Get("stripExif") == "1" || r.URL.Query().Get("stripExif") == "true"
	s.serveAssetTier(w, r, itemID, tier, stripExif)
}

func (s *Service) serveAssetTier(w http.ResponseWriter, r *http.Request, itemID core.ID, tier string, stripExif bool) {
	ctx := r.Context()
	entry, err := s.store.PhotoAssets().Get(ctx, itemID)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	item, err := s.store.Items().Get(ctx, itemID)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	origPath := filepath.FromSlash(item.Path)

	switch tier {
	case "motion":
		if entry.Asset.MotionLength <= 0 {
			http.Error(w, "not a motion photo", http.StatusNotFound)
			return
		}
		f, err := s.openStorageFile(ctx, item.Path)
		if err != nil {
			http.Error(w, "file unavailable", http.StatusNotFound)
			return
		}
		defer f.Close()
		sr := io.NewSectionReader(f, entry.Asset.MotionOffset, entry.Asset.MotionLength)
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeContent(w, r, itemID.String()+".mp4", entry.Asset.UpdatedAt, sr)
		return

	case "video":
		if entry.Asset.MediaType != core.PhotoMediaVideo {
			http.Error(w, "not a video asset", http.StatusBadRequest)
			return
		}
		if strings.HasPrefix(item.Path, core.RemoteScheme) {
			f, err := s.openStorageFile(ctx, item.Path)
			if err != nil {
				http.Error(w, "file unavailable", http.StatusNotFound)
				return
			}
			defer f.Close()
			http.ServeContent(w, r, entry.Asset.OriginalFileName, entry.Asset.UpdatedAt, f)
			return
		}
		vidPath, isTranscoded, err := s.GetOrTranscodeVideo(ctx, itemID)
		if err != nil {
			http.Error(w, "video unavailable", http.StatusNotFound)
			return
		}
		if isTranscoded {
			w.Header().Set("Content-Type", "video/mp4")
		}
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, vidPath)
		return

	case "original":
		if stripExif && entry.Asset.MediaType == core.PhotoMediaImage {
			// Re-encode without EXIF/GPS metadata to protect family location privacy,
			// supporting HEIC/AVIF/JXL/RAW via ExtractRawPreview + FallbackDecoder.
			raw, err := s.readStorageFile(ctx, item.Path)
			if err != nil {
				http.Error(w, "file unavailable", http.StatusNotFound)
				return
			}
			rendered, format, err := imaging.StripExif(raw, imaging.PhotoOptions{
				Quality:         92,
				FallbackDecoder: s.ffmpegDecodeImage(ctx, item.Path),
			})
			if err != nil {
				http.Error(w, "strip exif failed", http.StatusInternalServerError)
				return
			}
			mime, _ := format.MimeType()
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Cache-Control", "private, max-age=86400")
			_, _ = w.Write(rendered)
			return
		}
		if strings.HasPrefix(item.Path, core.RemoteScheme) {
			f, err := s.openStorageFile(ctx, item.Path)
			if err != nil {
				http.Error(w, "file unavailable", http.StatusNotFound)
				return
			}
			defer f.Close()
			http.ServeContent(w, r, entry.Asset.OriginalFileName, entry.Asset.UpdatedAt, f)
			return
		}
		http.ServeFile(w, r, origPath)
		return

	case "thumb", "preview", "fullsize", "orig_preview":
		actualTier := tier
		forceOriginal := tier == "orig_preview" || r.URL.Query().Get("original") == "1"
		if tier == "orig_preview" {
			actualTier = "preview"
		}
		edited := entry.Asset.IsEdited && !forceOriginal
		p := s.tierPath(itemID, edited, actualTier)
		if _, err := os.Stat(p); err != nil {
			// On-demand render fallback if cache is cold.
			if edited && len(entry.Edits) > 0 {
				_ = s.RenderEditedTiers(ctx, itemID, entry.Edits)
			} else if raw, rerr := s.readStorageFile(ctx, item.Path); rerr == nil && entry.Asset.MediaType == core.PhotoMediaImage {
				if tiers, perr := imaging.ProcessPhoto(raw, s.photoImagingOptions(ctx, actualTier == "fullsize", item.Path)); perr == nil {
					_ = s.writeCachedTiers(itemID, false, tiers)
				}
			}
		}
		if _, err := os.Stat(p); err != nil {
			// Fallback to preview/original when fullsize wasn't needed.
			if actualTier == "fullsize" {
				if strings.HasPrefix(item.Path, core.RemoteScheme) {
					if f, ferr := s.openStorageFile(ctx, item.Path); ferr == nil {
						defer f.Close()
						http.ServeContent(w, r, entry.Asset.OriginalFileName, entry.Asset.UpdatedAt, f)
						return
					}
				} else {
					http.ServeFile(w, r, origPath)
					return
				}
			}
			http.Error(w, "thumbnail unavailable", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/webp")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		http.ServeFile(w, r, p)
		return

	default:
		http.Error(w, "unknown tier", http.StatusBadRequest)
	}
}

func (s *Service) handleStartUpload(w http.ResponseWriter, r *http.Request, user core.User, forcedAlbumID *core.ID, isGuest bool) {
	ctx := r.Context()
	maxBytes := int64(maxAuthUploadBytes)
	if isGuest {
		maxBytes = maxGuestUploadBytes
		// P0-01: Guest uploads through public shared links must be single-request
		// within the 256 MiB guest cap; never emit an auth-only /photos/upload/{id} resume URL.
		if r.Header.Get("Upload-Complete") == "?0" {
			http.Error(w, "resumable chunked upload is not supported on guest links", http.StatusBadRequest)
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	// Resolve target managed upload library.
	libIDStr := r.Header.Get("X-Mavio-Library-Id")
	if libIDStr == "" {
		libIDStr = r.URL.Query().Get("libraryId")
	}
	filename := r.Header.Get("X-Mavio-Filename")
	if filename == "" {
		filename = r.URL.Query().Get("filename")
	}
	if filename == "" {
		filename = "upload_" + time.Now().UTC().Format("20060102_150405") + ".jpg"
	}
	filename = filepath.Base(strings.ReplaceAll(filename, "\\", "/"))

	lib, err := s.resolveUploadLibrary(ctx, user, libIDStr, filename)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var liveVidID *core.ID
	if lv := r.Header.Get("X-Mavio-Live-Photo-Video-Id"); lv != "" {
		if id, perr := core.ParseID(lv); perr == nil {
			liveVidID = &id
		}
	}
	isMotion := r.Header.Get("X-Mavio-Is-Live-Photo-Motion") == "1" || r.Header.Get("X-Mavio-Is-Live-Photo-Motion") == "true"

	var takenAt time.Time
	if ts := r.Header.Get("X-Mavio-Taken-At"); ts != "" {
		if parsed, perr := time.Parse(time.RFC3339, ts); perr == nil {
			takenAt = parsed.UTC()
		}
	}
	offsetMin, _ := strconv.Atoi(r.Header.Get("X-Mavio-Local-Offset"))
	expectedSHA := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Mavio-Sha256")))

	// Check instant deduplication if expectedSHA was sent up front.
	if expectedSHA != "" {
		if rawHash, derr := hex.DecodeString(expectedSHA); derr == nil {
			if existing, cerr := s.store.PhotoAssets().CheckHashes(ctx, user.ID, &lib.ID, [][]byte{rawHash}); cerr == nil {
				if dupID, ok := existing[expectedSHA]; ok {
					writeJSON(w, http.StatusOK, map[string]any{"itemId": dupID.String(), "status": "duplicate"})
					return
				}
			}
		}
	}

	uploadComplete := r.Header.Get("Upload-Complete") != "?0"
	totalLen, _ := strconv.ParseInt(r.Header.Get("Upload-Length"), 10, 64)
	if totalLen > maxBytes {
		http.Error(w, "upload exceeds maximum allowed size", http.StatusRequestEntityTooLarge)
		return
	}
	if totalLen <= 0 && r.ContentLength > 0 {
		totalLen = r.ContentLength
	}
	if totalLen > 0 {
		if err := s.CheckQuota(ctx, user.ID, totalLen); err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
	}

	if err := os.MkdirAll(s.uploadDir, 0o755); err != nil {
		http.Error(w, "upload dir unavailable", http.StatusInternalServerError)
		return
	}
	uploadID := core.NewID().String()
	tmpPath := filepath.Join(s.uploadDir, uploadID+".part")
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		http.Error(w, "cannot create temp file", http.StatusInternalServerError)
		return
	}

	var src io.Reader = r.Body
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(64 << 20); err == nil {
			if mf, hdr, ferr := r.FormFile("file"); ferr == nil {
				defer mf.Close()
				src = mf
				if hdr.Filename != "" {
					filename = filepath.Base(strings.ReplaceAll(hdr.Filename, "\\", "/"))
				}
			}
		}
	}
	written, copyErr := io.Copy(f, src)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		var maxErr *http.MaxBytesError
		if errors.As(copyErr, &maxErr) {
			http.Error(w, "upload exceeds maximum allowed size", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "upload write failed", http.StatusInternalServerError)
		return
	}
	// P0-01: Always verify quota against actual written bytes (covers chunked transfers
	// without Upload-Length or forged tiny Upload-Length headers).
	if totalLen > 0 && written > totalLen {
		_ = os.Remove(tmpPath)
		http.Error(w, "upload body exceeds declared Upload-Length", http.StatusRequestEntityTooLarge)
		return
	}
	if err := s.CheckQuota(ctx, user.ID, max(totalLen, written)); err != nil {
		_ = os.Remove(tmpPath)
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	}

	sess := &uploadSession{
		ID:                 uploadID,
		UserID:             user.ID,
		LibraryID:          lib.ID,
		AlbumID:            forcedAlbumID,
		Filename:           filename,
		TempPath:           tmpPath,
		TotalLength:        totalLen,
		Offset:             written,
		ExpectedSHA256:     expectedSHA,
		DeviceID:           r.Header.Get("X-Mavio-Device-Id"),
		DeviceAssetID:      r.Header.Get("X-Mavio-Device-Asset-Id"),
		TakenAt:            takenAt,
		LocalOffsetMinutes: offsetMin,
		LivePhotoVideoID:   liveVidID,
		IsLivePhotoMotion:  isMotion,
		CreatedAt:          time.Now().UTC(),
	}

	if !uploadComplete {
		s.saveUploadSession(ctx, sess)
		w.Header().Set("Location", "/photos/upload/"+uploadID)
		w.Header().Set("Upload-Offset", strconv.FormatInt(written, 10))
		w.Header().Set("Upload-Complete", "?0")
		writeJSON(w, http.StatusCreated, map[string]any{"uploadId": uploadID, "offset": written, "status": "partial"})
		return
	}

	s.finalizeUpload(w, r, sess, lib)
}

func (s *Service) handleQueryUpload(w http.ResponseWriter, r *http.Request, user core.User, headOnly bool) {
	uploadID := r.PathValue("upload_id")
	sess, ok := s.loadUploadSession(r.Context(), uploadID)
	if !ok || sess.UserID != user.ID {
		http.Error(w, "upload session not found", http.StatusNotFound)
		return
	}
	sess.mu.Lock()
	off := sess.Offset
	total := sess.TotalLength
	sess.mu.Unlock()
	w.Header().Set("Upload-Offset", strconv.FormatInt(off, 10))
	w.Header().Set("Upload-Complete", "?0")
	if total > 0 {
		w.Header().Set("Upload-Length", strconv.FormatInt(total, 10))
	}
	if headOnly {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uploadId": uploadID, "offset": off, "totalLength": total, "status": "partial"})
}

func (s *Service) handleCancelUpload(w http.ResponseWriter, r *http.Request, user core.User) {
	uploadID := r.PathValue("upload_id")
	sess, ok := s.loadUploadSession(r.Context(), uploadID)
	if !ok || sess.UserID != user.ID {
		http.Error(w, "upload session not found", http.StatusNotFound)
		return
	}
	sess.mu.Lock()
	tmpPath := sess.TempPath
	sess.mu.Unlock()
	s.removeUploadSession(r.Context(), uploadID)
	_ = os.Remove(tmpPath)
	_ = os.Remove(tmpPath + ".xmp")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleUploadSidecar(w http.ResponseWriter, r *http.Request, user core.User) {
	uploadID := r.PathValue("upload_id")
	sess, ok := s.loadUploadSession(r.Context(), uploadID)
	if !ok || sess.UserID != user.ID {
		http.Error(w, "upload session not found", http.StatusNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read sidecar failed", http.StatusBadRequest)
		return
	}
	if err := imaging.ValidateXML(data); err != nil {
		http.Error(w, "invalid xmp sidecar xml", http.StatusBadRequest)
		return
	}
	if err := os.WriteFile(sess.TempPath+".xmp", data, 0o644); err != nil {
		http.Error(w, "write sidecar failed", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleResumeUpload(w http.ResponseWriter, r *http.Request, user core.User) {
	uploadID := r.PathValue("upload_id")
	sess, ok := s.loadUploadSession(r.Context(), uploadID)
	if !ok || sess.UserID != user.ID {
		http.Error(w, "upload session not found", http.StatusNotFound)
		return
	}

	sess.mu.Lock()
	defer sess.mu.Unlock()
	// P0-01: Enforce remaining single-file byte budget (declared Upload-Length or maxAuthUploadBytes).
	capBytes := int64(maxAuthUploadBytes)
	if sess.TotalLength > 0 && sess.TotalLength < capBytes {
		capBytes = sess.TotalLength
	}
	remaining := capBytes - sess.Offset
	if remaining <= 0 {
		s.removeUploadSession(r.Context(), uploadID)
		_ = os.Remove(sess.TempPath)
		_ = os.Remove(sess.TempPath + ".xmp")
		http.Error(w, "upload exceeds maximum allowed size", http.StatusRequestEntityTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, remaining)

	providedOffset, err := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
	if err != nil || providedOffset != sess.Offset {
		w.Header().Set("Upload-Offset", strconv.FormatInt(sess.Offset, 10))
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":          "offset mismatch",
			"expectedOffset": sess.Offset,
			"providedOffset": providedOffset,
		})
		return
	}

	f, err := os.OpenFile(sess.TempPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		http.Error(w, "temp file missing", http.StatusInternalServerError)
		return
	}
	n, copyErr := io.Copy(f, r.Body)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		var maxErr *http.MaxBytesError
		if errors.As(copyErr, &maxErr) {
			s.removeUploadSession(r.Context(), uploadID)
			_ = os.Remove(sess.TempPath)
			_ = os.Remove(sess.TempPath + ".xmp")
			http.Error(w, "upload exceeds maximum allowed size", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "chunk write failed", http.StatusInternalServerError)
		return
	}
	sess.Offset += n
	// P0-01: Re-check user quota against cumulative bytes on every PATCH chunk.
	if qerr := s.CheckQuota(r.Context(), user.ID, sess.Offset); qerr != nil {
		s.removeUploadSession(r.Context(), uploadID)
		_ = os.Remove(sess.TempPath)
		_ = os.Remove(sess.TempPath + ".xmp")
		http.Error(w, qerr.Error(), http.StatusRequestEntityTooLarge)
		return
	}

	if r.Header.Get("Upload-Complete") == "?0" {
		s.saveUploadSession(r.Context(), sess)
		w.Header().Set("Upload-Offset", strconv.FormatInt(sess.Offset, 10))
		w.Header().Set("Upload-Complete", "?0")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	s.removeUploadSession(r.Context(), uploadID)

	lib, err := s.store.Libraries().Get(r.Context(), sess.LibraryID)
	if err != nil {
		_ = os.Remove(sess.TempPath)
		http.Error(w, "library missing", http.StatusNotFound)
		return
	}
	s.finalizeUpload(w, r, sess, lib)
}

func (s *Service) finalizeUpload(w http.ResponseWriter, r *http.Request, sess *uploadSession, lib core.Library) {
	ctx := r.Context()
	defer os.Remove(sess.TempPath)

	// P0-01 & R2-P2-02: Atomically reserve actual bytes on disk in a short
	// critical section (per-user in-flight quota) without holding quotaMu across
	// SHA-256 hashing, cross-disk copy, ffmpeg, WASM thumbnails or ONNX inference.
	if fi, serr := os.Stat(sess.TempPath); serr == nil && fi.Size() > 0 {
		releaseQuota, qerr := s.reserveQuota(ctx, sess.UserID, fi.Size())
		if qerr != nil {
			_ = os.Remove(sess.TempPath + ".xmp")
			http.Error(w, qerr.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		defer releaseQuota()
	}

	actualHash, err := hashFileSHA256(sess.TempPath)
	if err != nil {
		http.Error(w, "hash verification failed", http.StatusInternalServerError)
		return
	}
	actualHex := hex.EncodeToString(actualHash)
	if sess.ExpectedSHA256 != "" && actualHex != sess.ExpectedSHA256 {
		http.Error(w, "sha256 checksum mismatch", http.StatusBadRequest)
		return
	}

	// Render human-readable storage template path below library root.
	if len(lib.Paths) == 0 {
		http.Error(w, "library has no root path", http.StatusBadRequest)
		return
	}
	rootDir := filepath.FromSlash(lib.Paths[0])
	ext := strings.TrimPrefix(filepath.Ext(sess.Filename), ".")
	base := strings.TrimSuffix(sess.Filename, filepath.Ext(sess.Filename))
	itemID := core.NewID()
	taken := sess.TakenAt
	if taken.IsZero() {
		taken = time.Now().UTC()
	}
	var storageLabel string
	if us, uerr := s.store.PhotoExtras().GetUserSettings(ctx, sess.UserID); uerr == nil {
		storageLabel = us.StorageLabel
	}
	tmpl := lib.StorageTemplate
	if tmpl == "" {
		if sysCfg, cerr := s.store.PhotoExtras().GetSystemConfig(ctx); cerr == nil && sysCfg.DefaultStorageTemplate != "" {
			tmpl = sysCfg.DefaultStorageTemplate
		}
	}
	rel, err := core.RenderStorageTemplate(tmpl, core.StorageTemplateMeta{
		TakenAt:            taken,
		LocalOffsetMinutes: sess.LocalOffsetMinutes,
		Filename:           base,
		Extension:          ext,
		AssetID:            itemID,
		StorageLabel:       storageLabel,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	destPath := uniqueDestPath(filepath.Join(rootDir, filepath.FromSlash(rel)))
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		http.Error(w, "cannot create destination folder", http.StatusInternalServerError)
		return
	}
	if err := moveFile(sess.TempPath, destPath); err != nil {
		http.Error(w, "cannot save uploaded file", http.StatusInternalServerError)
		return
	}
	if _, xerr := os.Stat(sess.TempPath + ".xmp"); xerr == nil {
		_ = moveFile(sess.TempPath+".xmp", destPath+".xmp")
	}

	kind := core.KindPhoto
	if isVideoExt(ext) {
		kind = core.KindVideo
	}
	now := time.Now().UTC()
	item := core.Item{
		ID:        itemID,
		LibraryID: lib.ID,
		Kind:      kind,
		Name:      base,
		Path:      filepath.ToSlash(destPath),
		DateAdded: now,
	}
	if err := s.store.Items().Upsert(ctx, item); err != nil {
		http.Error(w, "save item failed", http.StatusInternalServerError)
		return
	}
	ingested, err := s.IngestFile(ctx, IngestParams{
		Item:               item,
		OwnerID:            sess.UserID,
		FilePath:           destPath,
		DeviceID:           sess.DeviceID,
		DeviceAssetID:      sess.DeviceAssetID,
		TakenAtOverride:    sess.TakenAt,
		LocalOffsetMinutes: sess.LocalOffsetMinutes,
		LivePhotoVideoID:   sess.LivePhotoVideoID,
		IsLivePhotoMotion:  sess.IsLivePhotoMotion,
	})
	if err != nil {
		http.Error(w, "ingest photo failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if sess.AlbumID != nil && !sess.AlbumID.IsZero() {
		_, _ = s.store.PhotoAlbums().AddAssets(ctx, *sess.AlbumID, sess.UserID, []core.ID{itemID})
	}
	s.TriggerWorkflows(ctx, sess.UserID, "asset.upload", []core.ID{itemID})

	w.Header().Set("Upload-Complete", "?1")
	writeJSON(w, http.StatusCreated, map[string]any{
		"itemId":    ingested.Asset.ItemID.String(),
		"status":    "created",
		"updateSeq": ingested.Asset.UpdateSeq,
	})
}

func (s *Service) resolveUploadLibrary(ctx context.Context, user core.User, libIDStr, filename string) (core.Library, error) {
	if libIDStr != "" {
		id, err := core.ParseID(libIDStr)
		if err != nil {
			return core.Library{}, errors.New("invalid library_id")
		}
		lib, err := s.store.Libraries().Get(ctx, id)
		if err != nil {
			return core.Library{}, errors.New("library not found")
		}
		if !lib.ManagedUpload {
			return core.Library{}, errors.New("library does not accept uploads")
		}
		access := user.EffectiveAccess()
		if !access.CanSeeLibrary(&lib) {
			return core.Library{}, errors.New("forbidden library")
		}
		return lib, nil
	}

	wantKind := core.LibraryPhotos
	if isVideoExt(strings.TrimPrefix(filepath.Ext(filename), ".")) {
		wantKind = core.LibraryHomeVideos
	}
	libs, err := s.store.Libraries().List(ctx)
	if err != nil {
		return core.Library{}, err
	}
	access := user.EffectiveAccess()
	var fallback *core.Library
	for i := range libs {
		l := &libs[i]
		if !l.ManagedUpload || !access.CanSeeLibrary(l) {
			continue
		}
		// Prefer user's own managed upload library matching the natural media kind.
		if l.OwnerUserID != nil && *l.OwnerUserID == user.ID && l.Kind == wantKind {
			return *l, nil
		}
		if l.Kind == wantKind && fallback == nil {
			fallback = l
		} else if fallback == nil && (l.Kind == core.LibraryPhotos || l.Kind == core.LibraryHomeVideos) {
			fallback = l
		}
	}
	if fallback != nil {
		return *fallback, nil
	}
	return core.Library{}, errors.New("no managed upload library configured")
}

func (s *Service) handleDownloadArchive(w http.ResponseWriter, r *http.Request, user core.User) {
	var body struct {
		ItemIDs       []string `json:"itemIds"`
		AlbumID       string   `json:"albumId"`
		Edited        bool     `json:"edited"`
		IncludeMotion bool     `json:"includeMotion"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	useEdited := body.Edited || r.URL.Query().Get("edited") == "1" || r.URL.Query().Get("edited") == "true"
	includeMotion := body.IncludeMotion || r.URL.Query().Get("includeMotion") == "1" || r.URL.Query().Get("includeMotion") == "true"
	ctx := r.Context()
	var ids []core.ID
	archiveName := "mavio-photos.zip"
	isAuthorizedAlbum := false
	if body.AlbumID != "" {
		aid, err := core.ParseID(body.AlbumID)
		if err != nil {
			http.Error(w, "invalid albumId", http.StatusBadRequest)
			return
		}
		al, err := s.store.PhotoAlbums().Get(ctx, aid)
		if err != nil {
			http.Error(w, "album not found", http.StatusNotFound)
			return
		}
		allowed := al.OwnerID == user.ID || (al.AutoHome && !user.Disabled)
		if !allowed {
			if members, merr := s.store.PhotoAlbums().ListMembers(ctx, aid); merr == nil {
				for _, m := range members {
					if m.UserID == user.ID {
						allowed = true
						break
					}
				}
			}
		}
		if !allowed {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		isAuthorizedAlbum = true
		archiveName = sanitizeZipName(al.Name) + ".zip"
		ids, _ = s.store.PhotoAlbums().ListAssetIDs(ctx, aid)
	} else {
		for _, sID := range body.ItemIDs {
			if id, err := core.ParseID(sID); err == nil {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		http.Error(w, "no assets selected", http.StatusBadRequest)
		return
	}

	assets, _ := s.store.PhotoAssets().GetMany(ctx, ids)
	lockedToken := r.Header.Get("X-Mavio-Locked-Token")
	var allowedIDs []core.ID
	for _, id := range ids {
		entry, ok := assets[id]
		if !ok || entry.Asset.TrashedAt != nil {
			continue
		}
		if isAuthorizedAlbum {
			if entry.Asset.Visibility == core.PhotoVisibilityLocked ||
				entry.Asset.Visibility == core.PhotoVisibilityHidden {
				continue
			}
			allowedIDs = append(allowedIDs, id)
			continue
		}
		if err := s.CanReadAsset(ctx, user, &entry.Asset, lockedToken); err != nil {
			continue
		}
		allowedIDs = append(allowedIDs, id)
	}
	if len(allowedIDs) == 0 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	asciiFallback := asciiZipFallback(archiveName)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, asciiFallback, url.PathEscape(archiveName)))
	zw := zip.NewWriter(w)
	defer zw.Close()

	usedNames := map[string]int{}
	writeZipEntry := func(baseName string, src io.Reader) {
		name := baseName
		if c := usedNames[baseName]; c > 0 {
			ext := filepath.Ext(name)
			name = fmt.Sprintf("%s_%d%s", strings.TrimSuffix(name, ext), c, ext)
		}
		usedNames[baseName]++
		if fw, err := zw.Create(name); err == nil {
			_, _ = io.Copy(fw, src)
		}
	}
	for _, id := range allowedIDs {
		it, err := s.store.Items().Get(ctx, id)
		if err != nil {
			continue
		}
		entry := assets[id]
		if useEdited && entry.Asset.IsEdited {
			editedPath := s.tierPath(id, true, "fullsize")
			if ef, eerr := os.Open(editedPath); eerr == nil {
				base := strings.TrimSuffix(filepath.Base(it.Path), filepath.Ext(it.Path)) + "_edited.webp"
				writeZipEntry(base, ef)
				ef.Close()
				continue
			}
		}
		f, err := s.openStorageFile(ctx, it.Path)
		if err != nil {
			continue
		}
		writeZipEntry(filepath.Base(it.Path), f)
		f.Close()

		if includeMotion && entry.Asset.LivePhotoVideoID != nil {
			if mit, merr := s.store.Items().Get(ctx, *entry.Asset.LivePhotoVideoID); merr == nil {
				if mf, ferr := s.openStorageFile(ctx, mit.Path); ferr == nil {
					writeZipEntry(filepath.Base(mit.Path), mf)
					mf.Close()
				}
			}
		}
	}
}

func (s *Service) handlePublicMedia(w http.ResponseWriter, r *http.Request) {
	link, ok := s.authorizeSharedLink(w, r, r.PathValue("key"))
	if !ok {
		return
	}
	itemID, err := core.ParseID(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid asset id", http.StatusBadRequest)
		return
	}
	if !s.sharedLinkContains(r.Context(), link, itemID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	tier := r.PathValue("tier")
	if tier == "original" && !link.AllowDownload {
		http.Error(w, "download disabled", http.StatusForbidden)
		return
	}
	s.serveAssetTier(w, r, itemID, tier, !link.ShowExif)
}

func (s *Service) handlePublicUpload(w http.ResponseWriter, r *http.Request) {
	link, ok := s.authorizeSharedLink(w, r, r.PathValue("key"))
	if !ok {
		return
	}
	if !link.AllowUpload {
		http.Error(w, "guest upload disabled", http.StatusForbidden)
		return
	}
	owner, err := s.store.Users().Get(r.Context(), link.OwnerID)
	if err != nil {
		http.Error(w, "owner unavailable", http.StatusNotFound)
		return
	}
	targetAlbum := link.UploadTargetAlbum
	if targetAlbum == nil {
		targetAlbum = link.AlbumID
	}
	s.handleStartUpload(w, r, owner, targetAlbum, true)
}

func (s *Service) authorizeSharedLink(w http.ResponseWriter, r *http.Request, key string) (core.SharedLink, bool) {
	ctx := r.Context()
	link, err := s.store.PhotoShares().GetSharedLinkBySlug(ctx, key)
	if err != nil {
		sum := sha256.Sum256([]byte(key))
		link, err = s.store.PhotoShares().GetSharedLinkByTokenHash(ctx, hex.EncodeToString(sum[:]))
	}
	if err != nil {
		http.Error(w, "shared link not found", http.StatusNotFound)
		return core.SharedLink{}, false
	}
	if link.ExpiresAt != nil && time.Now().UTC().After(*link.ExpiresAt) {
		http.Error(w, "shared link expired", http.StatusGone)
		return core.SharedLink{}, false
	}
	if link.PasswordHash != "" {
		// Accept either a short-lived HMAC share grant (?grant=...) minted by
		// VerifySharedLink or the X-Mavio-Share-Password header (never require
		// plaintext passwords in URL queries).
		if grant := r.URL.Query().Get("grant"); grant != "" && s.VerifyShareGrant(link.ID, grant) {
			return link, true
		}
		pw := r.Header.Get("X-Mavio-Share-Password")
		ok, _, err := auth.VerifyPassword(link.PasswordHash, pw)
		if err != nil || !ok {
			http.Error(w, "password required", http.StatusUnauthorized)
			return core.SharedLink{}, false
		}
	}
	return link, true
}

func (s *Service) sharedLinkContains(ctx context.Context, link core.SharedLink, itemID core.ID) bool {
	var ids []core.ID
	if link.Kind == core.SharedLinkAlbum && link.AlbumID != nil {
		var err error
		ids, err = s.store.PhotoAlbums().ListAssetIDs(ctx, *link.AlbumID)
		if err != nil {
			return false
		}
	} else {
		ids = link.ItemIDs
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return false
	}
	// P0-02: Never serve assets moved to Trash, Locked Folder, or Hidden after sharing!
	isPubliclyVisible := func(a *core.PhotoAsset) bool {
		return a.TrashedAt == nil &&
			a.Visibility != core.PhotoVisibilityLocked &&
			a.Visibility != core.PhotoVisibilityHidden
	}
	if entry, ok := bundle[itemID]; ok {
		return isPubliclyVisible(&entry.Asset)
	}
	// Also allow linked Apple Live Photo companion video IDs ONLY when their parent
	// primary photo is in this link and remains publicly visible (not locked/trashed/hidden).
	for _, e := range bundle {
		if e.Asset.LivePhotoVideoID != nil && *e.Asset.LivePhotoVideoID == itemID {
			if !isPubliclyVisible(&e.Asset) {
				return false
			}
			// Also check the companion video asset itself is not trashed or locked.
			if vid, verr := s.store.PhotoAssets().Get(ctx, itemID); verr == nil {
				return vid.Asset.TrashedAt == nil && vid.Asset.Visibility != core.PhotoVisibilityLocked
			}
			return false
		}
	}
	return false
}

func isVideoExt(ext string) bool {
	switch strings.ToLower(ext) {
	case "mp4", "mov", "m4v", "mkv", "webm", "avi", "mts", "m2ts", "3gp":
		return true
	}
	return false
}

func uniqueDestPath(p string) string {
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 1; i < 10000; i++ {
		cand := fmt.Sprintf("%s_%d%s", base, i, ext)
		if _, err := os.Stat(cand); errors.Is(err, os.ErrNotExist) {
			return cand
		}
	}
	return fmt.Sprintf("%s_%s%s", base, core.NewID().String()[:8], ext)
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}

func sanitizeZipName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "album"
	}
	return strings.NewReplacer("/", "_", "\\", "_", `"`, "_", "\r", "_", "\n", "_").Replace(s)
}

func asciiZipFallback(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_ ")
	if out == "" || out == ".zip" {
		return "mavio-photos.zip"
	}
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
