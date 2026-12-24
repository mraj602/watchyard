// Package storetest opens hub databases for tests.
//
// Creating a database runs every migration, which under the race detector costs more than a
// second of CPU, and most hub tests create at least one. Open here migrates one database per
// test binary and starts each new one as a copy of it. Migrations themselves are tested in
// package store.
package storetest

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/mraj602/watchyard/internal/hub/store"
)

var template = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "wy-storetest-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "hub.db")
	st, err := store.Open(context.Background(), path, store.Options{})
	if err != nil {
		return nil, err
	}
	// Closing checkpoints the write-ahead log into the file read below.
	if err := st.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// Open is store.Open for tests. A database that does not exist yet starts already migrated;
// an existing file is opened as it is. Rows the migrations write carry the time the template
// was made, not opt.Now.
func Open(ctx context.Context, path string, opt store.Options) (*store.Store, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		b, err := template()
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			return nil, err
		}
	}
	return store.Open(ctx, path, opt)
}
