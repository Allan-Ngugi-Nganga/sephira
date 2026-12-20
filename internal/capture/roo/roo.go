// Package roo captures conversations stored by the Roo Code VS Code extension
// under its globalStorage tasks directory (override with SEPHIRA_ROO_DIR).
package roo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/vscodetasks"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const (
	// Source is the episode source tag for this adapter.
	Source = "roo-code"
	// storageID is Roo Code's VS Code globalStorage directory name.
	storageID = "rooveterinaryinc.roo-cline"
)

// DefaultDir returns the Roo Code tasks directory: SEPHIRA_ROO_DIR if set,
// otherwise the VS Code globalStorage tasks path for this platform.
func DefaultDir() (string, error) {
	if p := os.Getenv("SEPHIRA_ROO_DIR"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "Code", "User", "globalStorage", storageID, "tasks"), nil
	}
	return filepath.Join(home, ".config", "Code", "User", "globalStorage", storageID, "tasks"), nil
}

// Detect reports where Roo Code keeps its history and whether that directory
// exists.
func Detect() (path string, exists bool, err error) {
	path, err = DefaultDir()
	if err != nil {
		return "", false, err
	}
	info, statErr := os.Stat(path)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return path, false, nil
		}
		return path, false, fmt.Errorf("stat roo dir: %w", statErr)
	}
	return path, info.IsDir(), nil
}

// Discover lists task directories whose history is newer than since.
func Discover(since time.Time) ([]string, error) {
	dir, err := DefaultDir()
	if err != nil {
		return nil, err
	}
	return vscodetasks.Discover(dir, since)
}

// Read parses the conversation history of one Roo Code task directory.
func Read(taskDir string) ([]store.Episode, error) {
	return vscodetasks.Read(taskDir, Source)
}

// Checkpoint is the shared VS Code task checkpoint bound to the Roo source.
type Checkpoint struct {
	*vscodetasks.Checkpoint
}

// OpenCheckpoint loads or creates the checkpoint at path.
func OpenCheckpoint(path string) (*Checkpoint, error) {
	base, err := vscodetasks.OpenCheckpoint(path)
	if err != nil {
		return nil, err
	}
	return &Checkpoint{Checkpoint: base}, nil
}

// Import reads taskDir only when its history file changed.
func (c *Checkpoint) Import(taskDir string) ([]store.Episode, error) {
	return c.Checkpoint.Import(taskDir, Source)
}
