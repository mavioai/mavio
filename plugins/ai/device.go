// The ID of the machine, which logins such as Sign in with ChatGPT send the
// provider to tell installations apart: the host's (MAVIO_DEVICE_ID), from
// the machine's hardware ID or the server's ID; outside a host, made on
// first use and kept in the data folder, so that every later login sends
// the same.

package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// deviceID returns a function giving the machine's ID: host's when it is a
// UUID, else one read from file or, when it holds none, made and written
// there; without a file the ID lasts as long as the process.
func deviceID(host, file string) func() string {
	var (
		mu sync.Mutex
		id string
	)
	if uuidPattern.MatchString(host) {
		id = host
	}
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		if id != "" {
			return id
		}
		if file != "" {
			data, err := os.ReadFile(file)
			if err == nil {
				kept := strings.TrimSpace(string(data))
				if uuidPattern.MatchString(kept) {
					id = kept
					return id
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				panic(err)
			}
		}
		made := newUUID()
		if file != "" {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				panic(err)
			}
			if err := os.WriteFile(file, []byte(made+"\n"), 0o600); err != nil {
				panic(err)
			}
		}
		id = made
		return id
	}
}
