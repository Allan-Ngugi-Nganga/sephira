package opencode

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// Entry tracks one opencode db file's size, mtime, newest imported timestamp
// and total imported episode count.
type Entry struct {
	Size      int64     `json:"size"`
	ModTimeNS int64     `json:"mtime_ns"`
	LastTS    time.Time `json:"last_ts,omitempty"`
	Count     int       `json:"count"`
}

// Checkpoint persists per-DB import state as JSON.
type Checkpoint struct {
	path    string
	Entries map[string]Entry `json:"entries"`
}

// OpenCheckpoint loads the checkpoint at path or starts an empty one.
func OpenCheckpoint(path string) (*Checkpoint, error) {
	c := &Checkpoint{path: path, Entries: map[string]Entry{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return c, nil
		}
		return nil, fmt.Errorf("read checkpoint: %w", err)
	}
	if len(data) == 0 {
		return c, nil
	}
	var stored struct {
		Entries map[string]Entry `json:"entries"`
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse checkpoint: %w", err)
	}
	if stored.Entries != nil {
		c.Entries = stored.Entries
	}
	return c, nil
}

// Save atomically writes the checkpoint JSON file.
func (c *Checkpoint) Save() error {
	if c.path == "" {
		return errors.New("checkpoint path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return fmt.Errorf("create checkpoint dir: %w", err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encode checkpoint: %w", err)
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write checkpoint: %w", err)
	}
	if err := os.Rename(tmp, c.path); err != nil {
		return fmt.Errorf("replace checkpoint: %w", err)
	}
	return nil
}

// Import reads a DB when its size or mtime changed, emits episodes newer than
// the stored timestamp, and saves the checkpoint. Re-running imports nothing.
func (c *Checkpoint) Import(file string) ([]store.Episode, error) {
	key := filepath.Clean(file)
	info, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("stat opencode db: %w", err)
	}
	prev, seen := c.Entries[key]
	if seen && prev.Size == info.Size() && prev.ModTimeNS == info.ModTime().UnixNano() {
		return nil, nil
	}
	eps, err := Read(file)
	if err != nil {
		return nil, err
	}
	var kept []store.Episode
	for _, e := range eps {
		if seen && !prev.LastTS.IsZero() && !e.TS.After(prev.LastTS) {
			continue
		}
		kept = append(kept, e)
	}
	lastTS := prev.LastTS
	for _, e := range kept {
		if e.TS.After(lastTS) {
			lastTS = e.TS
		}
	}
	c.Entries[key] = Entry{
		Size:      info.Size(),
		ModTimeNS: info.ModTime().UnixNano(),
		LastTS:    lastTS,
		Count:     prev.Count + len(kept),
	}
	if err := c.Save(); err != nil {
		return kept, err
	}
	return kept, nil
}
