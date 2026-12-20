package vscodetasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// FileStamp identifies a version of a task history file.
type FileStamp struct {
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

// Checkpoint remembers the size and modification time of each task history
// already imported, keyed by task directory, and persists it as JSON.
type Checkpoint struct {
	path  string
	Files map[string]FileStamp `json:"files"`
}

// OpenCheckpoint loads the checkpoint at path, or starts an empty one when the
// file does not exist yet.
func OpenCheckpoint(path string) (*Checkpoint, error) {
	c := &Checkpoint{path: path, Files: map[string]FileStamp{}}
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
		Files map[string]FileStamp `json:"files"`
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse checkpoint: %w", err)
	}
	if stored.Files != nil {
		c.Files = stored.Files
	}
	return c, nil
}

// Import reads taskDir if its history file changed since the last import,
// records the new stamp and saves the checkpoint. Re-running imports nothing
// twice.
func (c *Checkpoint) Import(taskDir, source string) ([]store.Episode, error) {
	key := filepath.Clean(taskDir)
	info, err := os.Stat(historyPath(key))
	if err != nil {
		return nil, fmt.Errorf("stat task history: %w", err)
	}
	stamp := FileStamp{Size: info.Size(), ModTime: info.ModTime().UTC()}
	if prev, ok := c.Files[key]; ok && prev.Size == stamp.Size && prev.ModTime.Equal(stamp.ModTime) {
		return nil, nil
	}
	eps, err := Read(key, source)
	if err != nil {
		return nil, err
	}
	if c.Files == nil {
		c.Files = map[string]FileStamp{}
	}
	c.Files[key] = stamp
	if err := c.Save(); err != nil {
		return eps, err
	}
	return eps, nil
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
