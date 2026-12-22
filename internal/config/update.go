package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// LockName is the file in the state folder that Update holds while it changes config.toml.
// Not in the config folder, where wy owns config.toml only (paths.md section 2).
const LockName = "config.lock"

// Update changes <dir>/config.toml as one step against every other wy process: it takes the
// lock, loads the file as it is now, runs fn and saves. Without the lock, two commands run at
// the same moment each save what they loaded and one change is lost. An error from fn saves
// nothing. The File returned is the one saved.
func Update(dir, stateDir string, fn func(*File) error) (*File, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	unlock, err := lock(filepath.Join(stateDir, LockName))
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", FileName, err)
	}
	defer unlock()
	f, err := Load(dir)
	if err != nil {
		return nil, err
	}
	if err := fn(f); err != nil {
		return nil, err
	}
	return f, f.Save()
}
