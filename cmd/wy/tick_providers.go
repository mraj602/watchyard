package main

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/detach"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/provider/upload"
)

// providerUploadEvery is how often `wy tick` reads the other agent CLIs' usage and queues
// provider_usage and job_outcome records (record.md 4.14, 4.15).
const providerUploadEvery = 5 * time.Minute

// providerUploadTimeout bounds the provider reads of one tick.
const providerUploadTimeout = 15 * time.Second

// tickProviderUpload queues the provider records for the hub: job_outcome for every job
// outcome changed since it was last sent, and provider_usage for each signed-in Grok, agy or codex
// account (agy and codex keep their usage_poll cache). Nothing happens without a hub. It prints nothing;
// the records go out with this tick's flush.
func tickProviderUpload(ctx context.Context, d paths.Dirs, cfg config.Config, now time.Time) error {
	if cfg.Hub.URL == "" {
		return nil
	}
	if !detach.Debounce(filepath.Join(d.State.Path, "provider-upload.stamp"), providerUploadEvery, now) {
		return nil
	}
	opts, err := directEnv{dirs: d, cfg: cfg}.options()
	if err != nil {
		return err
	}
	o := upload.Options{StateDir: d.State.Path, OutboxDir: opts.OutboxDir, MachineID: opts.MachineID,
		Client: opts.Client, Fsync: cfg.Outbox.Fsync, Now: now}
	var errs []error
	if list, err := jobs.Open(d.State.Path).List(); err != nil {
		errs = append(errs, err)
	} else if _, err := upload.Jobs(o, list); err != nil {
		errs = append(errs, err)
	}
	if !cfg.Provider(string(provider.Grok)).Enabled && !cfg.Provider(string(provider.Agy)).Enabled &&
		!cfg.Provider(string(provider.Codex)).Enabled {
		return errors.Join(errs...)
	}
	enabled := registerProviders(&setupEnv{dirs: d}, cfg, nil)
	enabled[provider.Claude] = false // Claude's usage is limit_sample and web_usage
	ctx, cancel := context.WithTimeout(ctx, providerUploadTimeout)
	defer cancel()
	// The gather runs off to the side: whatever a stuck CLI does, the hub flush that follows
	// is delayed by at most providerUploadTimeout (a straggler is abandoned; tick is short-lived).
	done := make(chan error, 1)
	go func() {
		reps := gatherProviders(ctx, enabled, provider.GatherOptions{Models: true, Usage: true, Timeout: providerUploadTimeout})
		_, err := upload.Usage(o, reps)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			errs = append(errs, err)
		}
	case <-ctx.Done():
		errs = append(errs, errors.New("provider usage read timed out"))
	}
	return errors.Join(errs...)
}
