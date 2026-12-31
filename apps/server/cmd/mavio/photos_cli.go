package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
)

func newPhotosCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "photos",
		Short: "Photos & home videos utilities",
	}
	cmd.AddCommand(newPhotosUploadCommand())
	return cmd
}

func newPhotosUploadCommand() *cobra.Command {
	var (
		serverURL    string
		token        string
		libraryID    string
		albumName    string
		albumFromDir bool
		excludes     []string
		concurrency  int
		dryRun       bool
		recursive    bool
	)
	cmd := &cobra.Command{
		Use:   "upload [paths...]",
		Short: "Bulk upload photos and home videos to a Mavio server",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if serverURL == "" {
				serverURL = os.Getenv("MAVIO_SERVER_URL")
			}
			if serverURL == "" {
				serverURL = "http://127.0.0.1:8686"
			}
			if token == "" {
				token = os.Getenv("MAVIO_API_KEY")
			}
			if token == "" {
				return fmt.Errorf("missing authentication token: pass --token or set MAVIO_API_KEY")
			}
			if concurrency <= 0 {
				concurrency = 4
			}
			serverURL = strings.TrimRight(serverURL, "/")
			files, err := collectPhotoUploadFiles(args, recursive, excludes)
			if err != nil {
				return err
			}
			if len(files) == 0 {
				cmd.Println("No matching photo or video files found.")
				return nil
			}
			cmd.Printf("Found %d media files to process (concurrency=%d, dryRun=%v)\n", len(files), concurrency, dryRun)
			if dryRun {
				for _, f := range files {
					cmd.Printf("  [dry-run] %s\n", f)
				}
				return nil
			}
			client := &http.Client{Timeout: 10 * time.Minute}
			var uploaded, skipped, failed atomic.Int64
			albumCache := map[string]string{}
			getOrCreateAlbum := func(ctx context.Context, name string) string {
				if name == "" {
					return ""
				}
				if id, ok := albumCache[name]; ok {
					return id
				}
				body, _ := json.Marshal(map[string]any{"name": name})
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/v1/photos/albums", bytes.NewReader(body))
				if err != nil {
					return ""
				}
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("Content-Type", "application/json")
				resp, err := client.Do(req)
				if err != nil {
					return ""
				}
				defer resp.Body.Close()
				var res struct {
					Album struct {
						ID string `json:"id"`
					} `json:"album"`
				}
				if json.NewDecoder(resp.Body).Decode(&res) == nil && res.Album.ID != "" {
					albumCache[name] = res.Album.ID
					return res.Album.ID
				}
				return ""
			}

			// Pre-create fixed or directory-derived albums sequentially to avoid duplicate album creation.
			fileAlbumID := make(map[string]string, len(files))
			if albumName != "" {
				aid := getOrCreateAlbum(cmd.Context(), albumName)
				for _, f := range files {
					fileAlbumID[f] = aid
				}
			} else if albumFromDir {
				for _, f := range files {
					dir := filepath.Base(filepath.Dir(f))
					if dir != "" && dir != "." && dir != string(filepath.Separator) {
						fileAlbumID[f] = getOrCreateAlbum(cmd.Context(), dir)
					}
				}
			}

			g, gctx := errgroup.WithContext(cmd.Context())
			g.SetLimit(concurrency)
			for _, fpath := range files {
				g.Go(func() error {
					st, itemID, uerr := uploadOnePhoto(gctx, client, serverURL, token, libraryID, fpath)
					if uerr != nil {
						failed.Add(1)
						cmd.PrintErrf("  [fail] %s: %v\n", fpath, uerr)
						return nil
					}
					if st == "duplicate" {
						skipped.Add(1)
					} else {
						uploaded.Add(1)
					}
					if aid := fileAlbumID[fpath]; aid != "" && itemID != "" {
						body, _ := json.Marshal(map[string]any{"itemIds": []string{itemID}})
						req, _ := http.NewRequestWithContext(gctx, http.MethodPost, serverURL+"/v1/photos/albums/"+aid+"/assets", bytes.NewReader(body))
						req.Header.Set("Authorization", "Bearer "+token)
						req.Header.Set("Content-Type", "application/json")
						if resp, err := client.Do(req); err == nil {
							resp.Body.Close()
						}
					}
					return nil
				})
			}
			_ = g.Wait()
			cmd.Printf("Done: %d uploaded, %d duplicates skipped, %d failed\n", uploaded.Load(), skipped.Load(), failed.Load())
			if failed.Load() > 0 {
				return fmt.Errorf("%d files failed to upload", failed.Load())
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&serverURL, "server", "", "Mavio server URL (or MAVIO_SERVER_URL)")
	cmd.Flags().StringVar(&token, "token", "", "API key or bearer token (or MAVIO_API_KEY)")
	cmd.Flags().StringVar(&libraryID, "library-id", "", "Target managed upload library UUID")
	cmd.Flags().StringVar(&albumName, "album", "", "Add uploaded files to this album name")
	cmd.Flags().BoolVar(&albumFromDir, "album-from-dir", false, "Create albums named after each file's parent directory")
	cmd.Flags().StringSliceVar(&excludes, "exclude", nil, "Glob patterns to exclude (e.g. '*.tmp','@eaDir')")
	cmd.Flags().IntVar(&concurrency, "concurrency", 4, "Concurrent uploads")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "List files without uploading")
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", true, "Recurse into subdirectories")
	return cmd
}

var cliMediaExts = []string{
	".jpg", ".jpeg", ".png", ".webp", ".heic", ".heif", ".avif", ".jxl", ".gif", ".tif", ".tiff",
	".dng", ".cr2", ".cr3", ".nef", ".arw", ".raf", ".orf", ".rw2",
	".mp4", ".mov", ".m4v", ".mkv", ".webm", ".mts", ".m2ts", ".3gp",
}

func collectPhotoUploadFiles(roots []string, recursive bool, excludes []string) ([]string, error) {
	var out []string
	isExcluded := func(p string) bool {
		base := filepath.Base(p)
		if strings.HasPrefix(base, ".") {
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

func uploadOnePhoto(ctx context.Context, client *http.Client, serverURL, token, libraryID, fpath string) (status, itemID string, err error) {
	f, err := os.Open(fpath)
	if err != nil {
		return "", "", err
	}
	h := sha256.New()
	size, err := io.Copy(h, f)
	f.Close()
	if err != nil {
		return "", "", err
	}
	shaHex := hex.EncodeToString(h.Sum(nil))

	// Upload directly with X-Mavio-Sha256 (server performs instant dedup check).
	bodyFile, err := os.Open(fpath)
	if err != nil {
		return "", "", err
	}
	defer bodyFile.Close()
	fi, _ := bodyFile.Stat()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/photos/upload", bodyFile)
	if err != nil {
		return "", "", err
	}
	req.ContentLength = size
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Mavio-Filename", filepath.Base(fpath))
	req.Header.Set("X-Mavio-Sha256", shaHex)
	req.Header.Set("Upload-Complete", "?1")
	if libraryID != "" {
		req.Header.Set("X-Mavio-Library-Id", libraryID)
	}
	if fi != nil {
		req.Header.Set("X-Mavio-Taken-At", fi.ModTime().UTC().Format(time.RFC3339))
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", "", fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out struct {
		ItemID string `json:"itemId"`
		Status string `json:"status"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out.Status, out.ItemID, nil
}
