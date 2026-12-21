package antigravity

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// Checkpoint remembers the file size already imported for each chat file and
// persists it as JSON so capture resumes after a restart.
type Checkpoint struct {
	path    string
	Offsets map[string]int64 `json:"offsets"`
}

// OpenCheckpoint loads the checkpoint at path, or starts an empty one when the
// file does not exist yet.
func OpenCheckpoint(path string) (*Checkpoint, error) {
	c := &Checkpoint{path: path, Offsets: map[string]int64{}}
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
		Offsets map[string]int64 `json:"offsets"`
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse checkpoint: %w", err)
	}
	if stored.Offsets != nil {
		c.Offsets = stored.Offsets
	}
	return c, nil
}

// Offset returns the last processed size for file.
func (c *Checkpoint) Offset(file string) int64 {
	if c == nil {
		return 0
	}
	return c.Offsets[filepath.Clean(file)]
}

// SetOffset records the processed size for file.
func (c *Checkpoint) SetOffset(file string, offset int64) {
	if c.Offsets == nil {
		c.Offsets = map[string]int64{}
	}
	c.Offsets[filepath.Clean(file)] = offset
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

// Import reads a chat file when it is new or changed, advances its checkpoint
// and saves it. Re-running it imports nothing twice.
func (c *Checkpoint) Import(file string) ([]store.Episode, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if c.Offset(file) == size && size > 0 {
		return nil, nil
	}
	eps, err := Read(file)
	if err != nil {
		return nil, err
	}
	c.SetOffset(file, size)
	if err := c.Save(); err != nil {
		return eps, err
	}
	return eps, nil
}
