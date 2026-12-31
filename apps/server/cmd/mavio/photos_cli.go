package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
)

type photosCLIAuth struct {
	ServerURL string `json:"serverUrl"`
	Token     string `json:"token"`
}

func photosAuthFilePath(configDir string) string {
	if configDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			configDir = filepath.Join(home, ".config", "mavio")
		} else {
			configDir = "."
		}
	}
	return filepath.Join(configDir, "photos-auth.json")
}

func loadPhotosAuth(configDir string) photosCLIAuth {
	var a photosCLIAuth
	if data, err := os.ReadFile(photosAuthFilePath(configDir)); err == nil {
		_ = json.Unmarshal(data, &a)
	}
	return a
}

func resolvePhotosAuth(configDir, flagURL, flagToken string) (string, string) {
	saved := loadPhotosAuth(configDir)
	u := firstNonEmpty(flagURL, os.Getenv("MAVIO_SERVER_URL"), saved.ServerURL, "http://127.0.0.1:8686")
	t := firstNonEmpty(flagToken, os.Getenv("MAVIO_API_KEY"), saved.Token)
	return strings.TrimRight(u, "/"), t
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func newPhotosCommand() *cobra.Command {
	var configDir string
	cmd := &cobra.Command{
		Use:   "photos",
		Short: "Photos & home videos utilities (login, server-info, bulk/watch upload)",
	}
	cmd.PersistentFlags().StringVarP(&configDir, "config-dir", "d", "", "Directory where photos-auth.json is stored (default ~/.config/mavio)")
	cmd.AddCommand(
		newPhotosLoginCommand(&configDir),
		newPhotosLogoutCommand(&configDir),
		newPhotosServerInfoCommand(&configDir),
		newPhotosUploadCommand(&configDir),
	)
	return cmd
}

func newPhotosLoginCommand(configDir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "login <server-url> <api-key>",
		Short: "Persist Mavio server URL and API key for CLI uploads",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			u := strings.TrimRight(strings.TrimSpace(args[0]), "/")
			tok := strings.TrimSpace(args[1])
			p := photosAuthFilePath(*configDir)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				return err
			}
			data, err := json.MarshalIndent(photosCLIAuth{ServerURL: u, Token: tok}, "", "  ")
			if err != nil {
				return err
			}
			if err := os.WriteFile(p, data, 0o600); err != nil {
				return err
			}
			cmd.Printf("Logged in to %s (credentials saved to %s)\n", u, p)
			return nil
		},
	}
}

func newPhotosLogoutCommand(configDir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove stored Mavio Photos CLI credentials",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p := photosAuthFilePath(*configDir)
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return err
			}
			cmd.Println("Removed stored credentials.")
			return nil
		},
	}
}

func newPhotosServerInfoCommand(configDir *string) *cobra.Command {
	var serverURL, token string
	cmd := &cobra.Command{
		Use:   "server-info",
		Short: "Display Mavio server health and photo storage statistics",
		RunE: func(cmd *cobra.Command, _ []string) error {
			u, tok := resolvePhotosAuth(*configDir, serverURL, token)
			client := &http.Client{Timeout: 15 * time.Second}
			req, _ := http.NewRequestWithContext(cmd.Context(), http.MethodGet, u+"/v1/system/health", nil)
			resp, err := client.Do(req)
			if err != nil {
				return fmt.Errorf("connect %s: %w", u, err)
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			cmd.Printf("Server: %s (HTTP %d)\n%s\n", u, resp.StatusCode, strings.TrimSpace(string(body)))
			if tok != "" {
				sreq, _ := http.NewRequestWithContext(cmd.Context(), http.MethodGet, u+"/v1/photos/stats", nil)
				sreq.Header.Set("Authorization", "Bearer "+tok)
				if sresp, serr := client.Do(sreq); serr == nil {
					sb, _ := io.ReadAll(io.LimitReader(sresp.Body, 4096))
					sresp.Body.Close()
					cmd.Printf("Photos stats (HTTP %d): %s\n", sresp.StatusCode, strings.TrimSpace(string(sb)))
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&serverURL, "server", "", "Mavio server URL (or MAVIO_SERVER_URL)")
	cmd.Flags().StringVar(&token, "token", "", "API key or bearer token (or MAVIO_API_KEY)")
	return cmd
}

type cliUploadResult struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	ItemID string `json:"itemId,omitempty"`
	Error  string `json:"error,omitempty"`
	Delete bool   `json:"deletedLocal,omitempty"`
}

func newPhotosUploadCommand(configDir *string) *cobra.Command {
	var (
		serverURL        string
		token            string
		libraryID        string
		albumName        string
		albumFromDir     bool
		excludes         []string
		concurrency      int
		dryRun           bool
		recursive        bool
		includeHidden    bool
		skipHash         bool
		visibility       string
		deleteAfter      bool
		deleteDuplicates bool
		jsonOutput       bool
		noProgress       bool
		watchMode        bool
		watchIntervalSec int
	)
	cmd := &cobra.Command{
		Use:   "upload [paths...]",
		Short: "Bulk upload (or watch) photos and home videos to a Mavio server",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			u, tok := resolvePhotosAuth(*configDir, serverURL, token)
			if tok == "" {
				return fmt.Errorf("missing authentication token: run `mavio photos login`, pass --token, or set MAVIO_API_KEY")
			}
			if concurrency <= 0 {
				concurrency = 4
			}
			visProto := ""
			switch strings.ToLower(strings.TrimSpace(visibility)) {
			case "", "timeline":
				visProto = ""
			case "archive":
				visProto = "PHOTO_VISIBILITY_ARCHIVE"
			case "locked":
				visProto = "PHOTO_VISIBILITY_LOCKED"
			default:
				return fmt.Errorf("invalid --visibility %q (use timeline, archive, or locked)", visibility)
			}

			client := &http.Client{Timeout: 10 * time.Minute}
			albumCache := map[string]string{}
			var albumMu sync.Mutex
			getOrCreateAlbum := func(ctx context.Context, name string) (string, error) {
				if name == "" {
					return "", nil
				}
				albumMu.Lock()
				defer albumMu.Unlock()
				if id, ok := albumCache[name]; ok {
					return id, nil
				}
				body, _ := json.Marshal(map[string]any{"name": name})
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, u+"/v1/photos/albums", bytes.NewReader(body))
				if err != nil {
					return "", err
				}
				req.Header.Set("Authorization", "Bearer "+tok)
				req.Header.Set("Content-Type", "application/json")
				resp, err := client.Do(req)
				if err != nil {
					return "", err
				}
				defer resp.Body.Close()
				if resp.StatusCode >= 300 {
					msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
					return "", fmt.Errorf("create album %q failed (http %d): %s", name, resp.StatusCode, strings.TrimSpace(string(msg)))
				}
				var res struct {
					Album struct {
						ID string `json:"id"`
					} `json:"album"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&res); err != nil || res.Album.ID == "" {
					return "", fmt.Errorf("create album %q returned empty album id", name)
				}
				albumCache[name] = res.Album.ID
				return res.Album.ID, nil
			}

			seenFiles := map[string]int64{}
			runPass := func(ctx context.Context) error {
				files, err := collectPhotoUploadFiles(args, recursive, includeHidden, excludes)
				if err != nil {
					return err
				}
				var todo []string
				for _, f := range files {
					fi, serr := os.Stat(f)
					if serr != nil {
						continue
					}
					if prev, ok := seenFiles[f]; ok && prev == fi.ModTime().UnixNano() {
						continue
					}
					todo = append(todo, f)
				}
				if len(todo) == 0 {
					if !watchMode && !jsonOutput {
						cmd.Println("No matching photo or video files found.")
					}
					return nil
				}
				if !jsonOutput {
					cmd.Printf("Processing %d media files (concurrency=%d, dryRun=%v)\n", len(todo), concurrency, dryRun)
				}
				if dryRun {
					var dryRes []cliUploadResult
					for _, f := range todo {
						if jsonOutput {
							dryRes = append(dryRes, cliUploadResult{Path: f, Status: "dry-run"})
						} else {
							cmd.Printf("  [dry-run] %s\n", f)
						}
					}
					if jsonOutput {
						_ = json.NewEncoder(cmd.OutOrStdout()).Encode(dryRes)
					}
					return nil
				}

				fileAlbumID := make(map[string]string, len(todo))
				if albumName != "" {
					aid, aerr := getOrCreateAlbum(ctx, albumName)
					if aerr != nil {
						return aerr
					}
					for _, f := range todo {
						fileAlbumID[f] = aid
					}
				} else if albumFromDir {
					for _, f := range todo {
						dir := filepath.Base(filepath.Dir(f))
						if dir != "" && dir != "." && dir != string(filepath.Separator) {
							aid, aerr := getOrCreateAlbum(ctx, dir)
							if aerr != nil {
								return aerr
							}
							fileAlbumID[f] = aid
						}
					}
				}

				var uploaded, skipped, failed, doneCount atomic.Int64
				var resMu sync.Mutex
				var results []cliUploadResult
				total := int64(len(todo))

				g, gctx := errgroup.WithContext(ctx)
				g.SetLimit(concurrency)
				for _, fpath := range todo {
					g.Go(func() error {
						st, itemID, sidecarPath, uerr := uploadOnePhoto(gctx, client, u, tok, libraryID, fpath, skipHash)
						cur := doneCount.Add(1)
						if uerr != nil {
							failed.Add(1)
							if jsonOutput {
								resMu.Lock()
								results = append(results, cliUploadResult{Path: fpath, Status: "error", Error: uerr.Error()})
								resMu.Unlock()
							} else {
								cmd.PrintErrf("  [fail %d/%d] %s: %v\n", cur, total, fpath, uerr)
							}
							return nil
						}
						if fi, serr := os.Stat(fpath); serr == nil {
							resMu.Lock()
							seenFiles[fpath] = fi.ModTime().UnixNano()
							resMu.Unlock()
						}
						// P0-03: Apply visibility & album assignment BEFORE deleting any local file,
						// and abort deletion if ANY post-upload step returns a non-2xx error.
						var postErr error
						if st != "duplicate" && visProto != "" && itemID != "" {
							patchBody, _ := json.Marshal(map[string]any{"itemIds": []string{itemID}, "visibility": visProto})
							preq, _ := http.NewRequestWithContext(gctx, http.MethodPatch, u+"/v1/photos/assets", bytes.NewReader(patchBody))
							preq.Header.Set("Authorization", "Bearer "+tok)
							preq.Header.Set("Content-Type", "application/json")
							presp, perr := client.Do(preq)
							if perr != nil {
								postErr = fmt.Errorf("set visibility %s: %w", visibility, perr)
							} else {
								msg, _ := io.ReadAll(io.LimitReader(presp.Body, 512))
								presp.Body.Close()
								if presp.StatusCode >= 300 {
									postErr = fmt.Errorf("set visibility %s: http %d: %s", visibility, presp.StatusCode, strings.TrimSpace(string(msg)))
								}
							}
						}
						if postErr == nil {
							if aid := fileAlbumID[fpath]; aid != "" && itemID != "" {
								body, _ := json.Marshal(map[string]any{"itemIds": []string{itemID}})
								req, _ := http.NewRequestWithContext(gctx, http.MethodPost, u+"/v1/photos/albums/"+aid+"/assets", bytes.NewReader(body))
								req.Header.Set("Authorization", "Bearer "+tok)
								req.Header.Set("Content-Type", "application/json")
								resp, err := client.Do(req)
								if err != nil {
									postErr = fmt.Errorf("add to album %s: %w", aid, err)
								} else {
									msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
									resp.Body.Close()
									if resp.StatusCode >= 300 {
										postErr = fmt.Errorf("add to album %s: http %d: %s", aid, resp.StatusCode, strings.TrimSpace(string(msg)))
									}
								}
							}
						}
						if postErr != nil {
							failed.Add(1)
							if jsonOutput {
								resMu.Lock()
								results = append(results, cliUploadResult{Path: fpath, Status: "error", ItemID: itemID, Error: postErr.Error()})
								resMu.Unlock()
							} else {
								cmd.PrintErrf("  [fail %d/%d] %s (local file preserved): %v\n", cur, total, fpath, postErr)
							}
							return nil
						}

						deletedLocal := false
						if st == "duplicate" {
							skipped.Add(1)
							if deleteDuplicates && itemID != "" {
								if os.Remove(fpath) == nil {
									deletedLocal = true
									if sidecarPath != "" {
										_ = os.Remove(sidecarPath)
									}
								}
							}
						} else {
							uploaded.Add(1)
							if deleteAfter && itemID != "" {
								if os.Remove(fpath) == nil {
									deletedLocal = true
									if sidecarPath != "" {
										_ = os.Remove(sidecarPath)
									}
								}
							}
						}
						if jsonOutput {
							resMu.Lock()
							results = append(results, cliUploadResult{Path: fpath, Status: st, ItemID: itemID, Delete: deletedLocal})
							resMu.Unlock()
						} else if !noProgress {
							cmd.Printf("  [%d/%d %s] %s\n", cur, total, st, filepath.Base(fpath))
						}
						return nil
					})
				}
				_ = g.Wait()
				if jsonOutput {
					_ = json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
						"uploaded": uploaded.Load(),
						"skipped":  skipped.Load(),
						"failed":   failed.Load(),
						"results":  results,
					})
				} else {
					cmd.Printf("Done: %d uploaded, %d duplicates skipped, %d failed\n", uploaded.Load(), skipped.Load(), failed.Load())
				}
				if failed.Load() > 0 && !watchMode {
					return fmt.Errorf("%d files failed to upload", failed.Load())
				}
				return nil
			}

			if !watchMode {
				return runPass(cmd.Context())
			}
			if watchIntervalSec <= 0 {
				watchIntervalSec = 5
			}
			watchCtx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if !jsonOutput {
				cmd.Printf("Watching %v every %ds for new/changed media (Ctrl+C to stop)...\n", args, watchIntervalSec)
			}
			if err := runPass(watchCtx); err != nil {
				cmd.PrintErrf("watch pass error: %v\n", err)
			}
			ticker := time.NewTicker(time.Duration(watchIntervalSec) * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-watchCtx.Done():
					return nil
				case <-ticker.C:
					if err := runPass(watchCtx); err != nil {
						cmd.PrintErrf("watch pass error: %v\n", err)
					}
				}
			}
		},
	}
	cmd.Flags().StringVar(&serverURL, "server", "", "Mavio server URL (or MAVIO_SERVER_URL)")
	cmd.Flags().StringVar(&token, "token", "", "API key or bearer token (or MAVIO_API_KEY)")
	cmd.Flags().StringVar(&libraryID, "library-id", "", "Target managed upload library UUID")
	cmd.Flags().StringVarP(&albumName, "album-name", "A", "", "Add uploaded files to this album name")
	cmd.Flags().BoolVarP(&albumFromDir, "album", "a", false, "Create albums named after each file's parent directory")
	cmd.Flags().StringSliceVarP(&excludes, "exclude", "i", nil, "Glob patterns to exclude (e.g. '*.tmp','@eaDir')")
	cmd.Flags().IntVarP(&concurrency, "concurrency", "c", 4, "Concurrent uploads")
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "List files without uploading")
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", true, "Recurse into subdirectories")
	cmd.Flags().BoolVarP(&includeHidden, "include-hidden", "H", false, "Include hidden files and directories")
	cmd.Flags().BoolVar(&skipHash, "skip-hash", false, "Skip client-side SHA-256 pre-hashing")
	cmd.Flags().StringVar(&visibility, "visibility", "timeline", "Visibility for newly uploaded assets (timeline, archive, locked)")
	cmd.Flags().BoolVar(&deleteAfter, "delete", false, "Delete local files after confirmed upload")
	cmd.Flags().BoolVar(&deleteDuplicates, "delete-duplicates", false, "Delete local files already present on the server")
	cmd.Flags().BoolVarP(&jsonOutput, "json-output", "j", false, "Emit machine-readable JSON summary")
	cmd.Flags().BoolVar(&noProgress, "no-progress", false, "Suppress per-file progress output")
	cmd.Flags().BoolVar(&watchMode, "watch", false, "Continuously watch directories and upload new media")
	cmd.Flags().IntVar(&watchIntervalSec, "watch-interval", 5, "Polling interval in seconds for --watch mode")
	return cmd
}

var cliMediaExts = []string{
	".jpg", ".jpeg", ".png", ".webp", ".heic", ".heif", ".avif", ".jxl", ".gif", ".tif", ".tiff",
	".dng", ".cr2", ".cr3", ".nef", ".arw", ".raf", ".orf", ".rw2",
	".mp4", ".mov", ".m4v", ".mkv", ".webm", ".mts", ".m2ts", ".3gp",
}

func collectPhotoUploadFiles(roots []string, recursive, includeHidden bool, excludes []string) ([]string, error) {
	var out []string
	isExcluded := func(p string) bool {
		base := filepath.Base(p)
		if !includeHidden && strings.HasPrefix(base, ".") {
			return true
		}
		for _, pat := range excludes {
			if ok, _ := filepath.Match(pat, base); ok {
				return true
			}
		}
		return false
	}
	for _, root := range roots {
		fi, err := os.Stat(root)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			if !isExcluded(root) && slices.Contains(cliMediaExts, strings.ToLower(filepath.Ext(root))) {
				out = append(out, root)
			}
			continue
		}
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			if d.IsDir() {
				if p != root && (!recursive || isExcluded(p)) {
					return filepath.SkipDir
				}
				return nil
			}
			if isExcluded(p) {
				return nil
			}
			if slices.Contains(cliMediaExts, strings.ToLower(filepath.Ext(p))) {
				out = append(out, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func findCompanionSidecar(fpath string) string {
	candidates := []string{
		fpath + ".xmp",
		fpath + ".XMP",
		strings.TrimSuffix(fpath, filepath.Ext(fpath)) + ".xmp",
		strings.TrimSuffix(fpath, filepath.Ext(fpath)) + ".XMP",
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}

func uploadOnePhoto(ctx context.Context, client *http.Client, serverURL, token, libraryID, fpath string, skipHash bool) (status, itemID, sidecarPath string, err error) {
	var size int64
	var shaHex string
	if !skipHash {
		f, err := os.Open(fpath)
		if err != nil {
			return "", "", "", err
		}
		h := sha256.New()
		size, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", "", "", err
		}
		shaHex = hex.EncodeToString(h.Sum(nil))
	}

	sidecarPath = findCompanionSidecar(fpath)
	bodyFile, err := os.Open(fpath)
	if err != nil {
		return "", "", "", err
	}
	defer bodyFile.Close()
	fi, _ := bodyFile.Stat()
	if skipHash && fi != nil {
		size = fi.Size()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/photos/upload", bodyFile)
	if err != nil {
		return "", "", "", err
	}
	req.ContentLength = size
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Mavio-Filename", filepath.Base(fpath))
	if shaHex != "" {
		req.Header.Set("X-Mavio-Sha256", shaHex)
	}
	// P0-03: When a companion .xmp sidecar exists, hold finalization (?0), attach
	// the sidecar via PUT /photos/upload/{id}/sidecar, then PATCH finalize (?1).
	if sidecarPath != "" {
		req.Header.Set("Upload-Complete", "?0")
		req.Header.Set("Upload-Length", strconv.FormatInt(size, 10))
	} else {
		req.Header.Set("Upload-Complete", "?1")
	}
	if libraryID != "" {
		req.Header.Set("X-Mavio-Library-Id", libraryID)
	}
	if fi != nil {
		req.Header.Set("X-Mavio-Taken-At", fi.ModTime().UTC().Format(time.RFC3339))
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", "", "", fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out struct {
		ItemID   string `json:"itemId"`
		UploadID string `json:"uploadId"`
		Offset   int64  `json:"offset"`
		Status   string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", "", "", fmt.Errorf("decode upload response: %w", err)
	}
	if sidecarPath != "" && out.Status != "duplicate" {
		if out.UploadID == "" {
			return "", "", "", errors.New("upload response missing uploadId for sidecar attachment")
		}
		scFile, serr := os.Open(sidecarPath)
		if serr != nil {
			return "", "", "", fmt.Errorf("open sidecar %s: %w", sidecarPath, serr)
		}
		scReq, _ := http.NewRequestWithContext(ctx, http.MethodPut, serverURL+"/photos/upload/"+out.UploadID+"/sidecar", scFile)
		scReq.Header.Set("Authorization", "Bearer "+token)
		scResp, serr := client.Do(scReq)
		scFile.Close()
		if serr != nil {
			return "", "", "", fmt.Errorf("upload sidecar %s: %w", sidecarPath, serr)
		}
		scMsg, _ := io.ReadAll(io.LimitReader(scResp.Body, 512))
		scResp.Body.Close()
		if scResp.StatusCode >= 300 {
			return "", "", "", fmt.Errorf("upload sidecar %s: http %d: %s", sidecarPath, scResp.StatusCode, strings.TrimSpace(string(scMsg)))
		}
		finReq, _ := http.NewRequestWithContext(ctx, http.MethodPatch, serverURL+"/photos/upload/"+out.UploadID, http.NoBody)
		finReq.Header.Set("Authorization", "Bearer "+token)
		finReq.Header.Set("Upload-Offset", strconv.FormatInt(out.Offset, 10))
		finReq.Header.Set("Upload-Complete", "?1")
		finResp, ferr := client.Do(finReq)
		if ferr != nil {
			return "", "", "", fmt.Errorf("finalize upload with sidecar: %w", ferr)
		}
		defer finResp.Body.Close()
		if finResp.StatusCode >= 300 {
			msg, _ := io.ReadAll(io.LimitReader(finResp.Body, 512))
			return "", "", "", fmt.Errorf("finalize upload with sidecar: http %d: %s", finResp.StatusCode, strings.TrimSpace(string(msg)))
		}
		var fin struct {
			ItemID string `json:"itemId"`
			Status string `json:"status"`
		}
		if err := json.NewDecoder(finResp.Body).Decode(&fin); err != nil {
			return "", "", sidecarPath, fmt.Errorf("decode sidecar finalize response: %w", err)
		}
		if fin.ItemID == "" {
			return "", "", sidecarPath, errors.New("sidecar finalize response missing itemId")
		}
		return fin.Status, fin.ItemID, sidecarPath, nil
	}
	if out.ItemID == "" {
		return "", "", sidecarPath, errors.New("upload response missing itemId")
	}
	return out.Status, out.ItemID, sidecarPath, nil
}
