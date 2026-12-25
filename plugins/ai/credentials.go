// The AI providers' credentials, kept in a file of the plugin's data folder
// that only the server's user can read.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
)

// fileCredentialStore keeps one credential per provider in a JSON file,
// written whole on every change. Writes are serialized, so an OAuth refresh
// never races a login.
type fileCredentialStore struct {
	mu          sync.Mutex
	path        string
	credentials map[string]ai.Credential
	order       []string
}

var _ ai.CredentialStore = (*fileCredentialStore)(nil)

// newFileCredentialStore opens the store at path, or one in memory when path is empty.
func newFileCredentialStore(path string) (*fileCredentialStore, error) {
	s := &fileCredentialStore{
		path:        path,
		credentials: make(map[string]ai.Credential),
	}
	if path == "" {
		return s, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read credentials: %w", err)
	}
	var stored map[string]ai.Credential
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse credentials: %w", err)
	}
	keys := make([]string, 0, len(stored))
	for id, cred := range stored {
		s.credentials[id] = cred
		keys = append(keys, id)
	}
	slices.Sort(keys)
	s.order = keys
	return s, nil
}

func (s *fileCredentialStore) Read(ctx context.Context, providerID string) (*ai.Credential, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cred, ok := s.credentials[providerID]
	if !ok {
		return nil, nil
	}
	copyCred := cred
	return &copyCred, nil
}

func (s *fileCredentialStore) List(ctx context.Context) ([]ai.CredentialInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ai.CredentialInfo, 0, len(s.order))
	for _, id := range s.order {
		if cred, ok := s.credentials[id]; ok {
			out = append(out, ai.CredentialInfo{ProviderID: id, Type: cred.Type})
		}
	}
	return out, nil
}

func (s *fileCredentialStore) Modify(ctx context.Context, providerID string, fn func(current *ai.Credential) (*ai.Credential, error)) (*ai.Credential, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var current *ai.Credential
	if c, ok := s.credentials[providerID]; ok {
		copyCred := c
		current = &copyCred
	}
	next, err := fn(current)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if next == nil {
		return current, nil
	}
	if _, existed := s.credentials[providerID]; !existed {
		s.order = append(s.order, providerID)
	}
	s.credentials[providerID] = *next
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	copyNext := *next
	return &copyNext, nil
}

func (s *fileCredentialStore) Delete(ctx context.Context, providerID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.credentials[providerID]; !ok {
		return nil
	}
	delete(s.credentials, providerID)
	s.order = slices.DeleteFunc(s.order, func(id string) bool { return id == providerID })
	return s.saveLocked()
}

func (s *fileCredentialStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create credentials dir: %w", err)
	}
	data, err := json.MarshalIndent(s.credentials, "", "\t")
	if err != nil {
		return fmt.Errorf("marshal credentials: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write credentials: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return fmt.Errorf("chmod credentials: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("rename credentials: %w", err)
	}
	return nil
}
