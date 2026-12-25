package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/provider/upload"
)

// A provider read that outlasts the tick is abandoned, and what it returns later writes
// nothing: the process is about to exit, and a write it cuts off leaves a temporary file.
func TestTickProviderUploadAbandonedReadWritesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WY_HOME", filepath.Join(home, "wy"))
	d, err := paths.Resolve(paths.FromOS())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(d.State.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	cfg.Hub.URL = "http://127.0.0.1:1"
	if !cfg.Provider("grok").Enabled {
		t.Fatal("this test needs a provider that is on by default")
	}
	release, returned := make(chan struct{}), make(chan struct{})
	oldT, oldG, oldF := providerUploadTimeout, providerUploadGrace, tickGather
	t.Cleanup(func() { providerUploadTimeout, providerUploadGrace, tickGather = oldT, oldG, oldF })
	providerUploadTimeout, providerUploadGrace = 10*time.Millisecond, 10*time.Millisecond
	tickGather = func(context.Context, map[provider.ID]bool, provider.GatherOptions) []provider.Report {
		defer close(returned)
		<-release
		return []provider.Report{{ID: provider.Grok, Enabled: true, Installed: true, Accounts: []provider.AccountReport{{
			Account: provider.Account{Provider: provider.Grok, Key: "default", SignedIn: true},
			Reading: &provider.Reading{Known: true, At: time.Now()},
		}}}}
	}
	if err := tickProviderUpload(context.Background(), d, cfg, time.Now()); err == nil {
		t.Fatal("want the timeout error")
	}
	close(release)
	<-returned
	time.Sleep(200 * time.Millisecond) // the old code queued and saved here
	if _, err := os.Stat(filepath.Join(d.State.Path, upload.File)); !os.IsNotExist(err) {
		t.Errorf("the abandoned read still saved %s (%v)", upload.File, err)
	}
}
