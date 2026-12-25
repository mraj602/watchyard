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
	d, cfg := providerTickSetup(t)
	release, returned := make(chan struct{}), make(chan struct{})
	providerUploadTimeout, providerUploadGrace = 10*time.Millisecond, 10*time.Millisecond
	tickGather = func(context.Context, map[provider.ID]bool, provider.GatherOptions) []provider.Report {
		defer close(returned)
		<-release
		return grokReading()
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

// A read that uses up its time still hands back what the other providers answered.
func TestTickProviderUploadKeepsWhatWasRead(t *testing.T) {
	d, cfg := providerTickSetup(t)
	providerUploadTimeout, providerUploadGrace = 50*time.Millisecond, 20*time.Second
	tickGather = func(ctx context.Context, _ map[provider.ID]bool, _ provider.GatherOptions) []provider.Report {
		<-ctx.Done() // the last provider hung until its command was killed
		return grokReading()
	}
	if err := tickProviderUpload(context.Background(), d, cfg, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.State.Path, upload.File)); err != nil {
		t.Errorf("the reading was not saved: %v", err)
	}
}

func grokReading() []provider.Report {
	return []provider.Report{{ID: provider.Grok, Enabled: true, Installed: true, Accounts: []provider.AccountReport{{
		Account: provider.Account{Provider: provider.Grok, Key: "default", SignedIn: true},
		Reading: &provider.Reading{Known: true, At: time.Now()},
	}}}}
}

// providerTickSetup is a machine with a hub and a provider on; it restores the seams.
func providerTickSetup(t *testing.T) (paths.Dirs, config.Config) {
	t.Helper()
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
	oldT, oldG, oldF := providerUploadTimeout, providerUploadGrace, tickGather
	t.Cleanup(func() { providerUploadTimeout, providerUploadGrace, tickGather = oldT, oldG, oldF })
	return d, cfg
}
