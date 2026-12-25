// Deleted sessions purged from PiG durable's database. PiG keeps every entry
// of a conversation; the plugin records the sessions it deletes and removes
// their conversations' rows when it next opens the database, before the
// harness reads it.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"

	chordsqlite "github.com/Pi-in-Go/PiG/chord/sqlite"
	"github.com/Pi-in-Go/PiG/durable/storage/sqlite/node"
)

// deletedSessions records the sessions deleted until they are purged.
type deletedSessions struct {
	mu   sync.Mutex
	file string
}

func newDeletedSessions(file string) *deletedSessions {
	return &deletedSessions{file: file}
}

func (d *deletedSessions) add(id string) error {
	if d.file == "" {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	ids, err := readDeletedIDs(d.file)
	if err != nil {
		return err
	}
	if slices.Contains(ids, id) {
		return nil
	}
	ids = append(ids, id)
	if err := os.MkdirAll(filepath.Dir(d.file), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	tmp := d.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, d.file)
}

// purge removes the conversations of the deleted sessions from the SQLite
// database at dbPath, along with the conversations they own and their
// documents, and forgets them. The database must not be open.
func (d *deletedSessions) purge(dbPath string) (int, error) {
	if d.file == "" {
		return 0, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	rawIDs, err := readDeletedIDs(d.file)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for _, s := range rawIDs {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			ids = append(ids, n)
		}
	}
	if len(ids) > 0 {
		if _, err := os.Stat(dbPath); err == nil {
			db, err := node.OpenNodeSqliteDatabase(dbPath, node.NodeSqliteDatabaseOptions{})
			if err != nil {
				return 0, fmt.Errorf("open sqlite database for purge: %w", err)
			}
			txErr := db.Transaction(func(tx chordsqlite.SqliteExecutor) error {
				return purgeConversations(tx, ids)
			})
			closeErr := db.Close()
			if txErr != nil {
				return 0, fmt.Errorf("purge deleted sessions: %w", txErr)
			}
			if closeErr != nil {
				return 0, fmt.Errorf("close sqlite database after purge: %w", closeErr)
			}
		}
		if err := os.WriteFile(d.file, []byte("[]"), 0o600); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

func readDeletedIDs(file string) ([]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var raw []any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		out = append(out, fmt.Sprint(v))
	}
	return out, nil
}

func purgeConversations(tx chordsqlite.SqliteExecutor, roots []int64) error {
	conversations := make(map[int64]bool, len(roots))
	next := roots
	for len(next) > 0 {
		for _, id := range next {
			conversations[id] = true
		}
		var found []int64
		for _, id := range next {
			rows, err := tx.All(
				`SELECT id FROM conversations WHERE owner_conversation_id = ?
				 UNION SELECT c.id FROM conversations c JOIN tasks t ON c.owner_task_id = t.id WHERE t.conversation_id = ?`,
				id,
				id,
			)
			if err != nil {
				return err
			}
			for _, row := range rows {
				childID, ok := asInt64(row["id"])
				if ok && !conversations[childID] {
					found = append(found, childID)
				}
			}
		}
		next = found
	}
	for id := range conversations {
		documents := `SELECT id FROM documents WHERE (scope_kind = 'conversation' AND owner_id = ?)
			OR (scope_kind = 'task' AND owner_id IN (SELECT id FROM tasks WHERE conversation_id = ?))`
		if err := tx.Run(`DELETE FROM document_revisions WHERE document_id IN (`+documents+`)`, id, id); err != nil {
			return err
		}
		if err := tx.Run(`DELETE FROM documents WHERE id IN (`+documents+`)`, id, id); err != nil {
			return err
		}
		for _, table := range []string{"entries", "tasks", "submissions"} {
			if err := tx.Run(`DELETE FROM `+table+` WHERE conversation_id = ?`, id); err != nil {
				return err
			}
		}
		if err := tx.Run(`DELETE FROM conversations WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

func asInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		return int64(n), true
	default:
		return 0, false
	}
}
