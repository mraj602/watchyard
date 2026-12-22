package config

import (
	"fmt"
	"sync"
	"testing"
)

// Changes made at the same moment are all kept.
func TestUpdateConcurrent(t *testing.T) {
	dir, state := t.TempDir(), t.TempDir()
	const n = 20
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Update(dir, state, func(f *File) error {
				return f.Set(fmt.Sprintf("next.accounts.claude-%d.mode", i), []string{NextModeOff})
			}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.Typed()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Next.Accounts) != n {
		t.Fatalf("%d accounts kept of %d", len(c.Next.Accounts), n)
	}
}
