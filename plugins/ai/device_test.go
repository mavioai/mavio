package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeviceID(t *testing.T) {
	t.Run("makes an ID once and keeps it in its file", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "device-id")
		first := deviceID("", file)()
		if !uuidPattern.MatchString(first) {
			t.Fatalf("got = %q, want UUID", first)
		}
		if got := deviceID("", file)(); got != first {
			t.Fatalf("got = %q, want = %q", got, first)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(data)); got != first {
			t.Fatalf("file = %q, want = %q", got, first)
		}
	})

	t.Run("replaces a file holding no UUID", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "device-id")
		if err := os.WriteFile(file, []byte("not-a-uuid\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		id := deviceID("", file)()
		if !uuidPattern.MatchString(id) {
			t.Fatalf("got = %q, want UUID", id)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(data)); got != id {
			t.Fatalf("file = %q, want = %q", got, id)
		}
	})

	t.Run("gives the host's ID, leaving the file alone", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "device-id")
		host := "0b7a9f1e-5c2d-5e8f-9a1b-2c3d4e5f6a7b"
		if got := deviceID(host, file)(); got != host {
			t.Fatalf("got = %q, want = %q", got, host)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("file should not exist, err = %v", err)
		}
	})

	t.Run("keeps an ID for the process without a file", func(t *testing.T) {
		get := deviceID("", "")
		first := get()
		if !uuidPattern.MatchString(first) {
			t.Fatalf("got = %q, want UUID", first)
		}
		if got := get(); got != first {
			t.Fatalf("got = %q, want = %q", got, first)
		}
	})
}
