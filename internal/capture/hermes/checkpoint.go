package hermes

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// Checkpoint remembers the last imported message timestamp (REAL unix seconds)
// per session and persists it as JSON so capture resumes after a restart.
type Checkpoint struct {
	path       string
	Timestamps map[string]float64 `json:"timestamps"`
}

// OpenCheckpoint loads the checkpoint at path, or starts an empty one when the
// file does not exist yet.
func OpenCheckpoint(path string) (*Checkpoint, error) {
	c := &Checkpoint{path: path, Timestamps: map[string]float64{}}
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
		Timestamps map[string]float64 `json:"timestamps"`
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse checkpoint: %w", err)
	}
	if stored.Timestamps != nil {
		c.Timestamps = stored.Timestamps
	}
	return c, nil
}

// LastTS returns the last imported timestamp for sessionID.
func (c *Checkpoint) LastTS(sessionID string) (float64, bool) {
	if c == nil {
		return 0, false
	}
	ts, ok := c.Timestamps[sessionID]
	return ts, ok
}

// SetLastTS records the last imported timestamp for sessionID.
func (c *Checkpoint) SetLastTS(sessionID string, ts float64) {
	if c.Timestamps == nil {
		c.Timestamps = map[string]float64{}
	}
	c.Timestamps[sessionID] = ts
}

// Save atomically writes the checkpoint to its JSON file.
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

// Import reads only messages newer than the session's checkpoint, advances the
// checkpoint and saves it. Re-running it imports nothing twice.
func (c *Checkpoint) Import(sessionID string) ([]store.Episode, error) {
	path, err := DefaultDB()
	if err != nil {
		return nil, err
	}
	var after *float64
	prev, hadPrev := c.LastTS(sessionID)
	if hadPrev {
		after = &prev
	}
	eps, maxTS, err := readFrom(path, sessionID, after)
	if err != nil {
		return nil, err
	}
	if maxTS > 0 && (!hadPrev || maxTS > prev) {
		c.SetLastTS(sessionID, maxTS)
		if err := c.Save(); err != nil {
			return eps, err
		}
	}
	return eps, nil
}
