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

// providerUploadTimeout bounds the provider reads of one tick, all together. providerUploadGrace
// is how much longer the tick waits for what was read by then: more than the 2 s a killed CLI's
// child may hold the pipe open (WaitDelay). tickGather is a test seam.
var (
	providerUploadTimeout = 15 * time.Second
	providerUploadGrace   = 3 * time.Second
	tickGather            = gatherProviders
)

// tickProviderUpload queues the provider records for the hub: job_outcome for every job
// outcome changed since it was last sent, and provider_usage for each signed-in Grok or agy
// account (agy keeps its usage_poll cache). Nothing happens without a hub. It prints nothing;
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
	if !cfg.Provider(string(provider.Grok)).Enabled && !cfg.Provider(string(provider.Agy)).Enabled {
		return errors.Join(errs...)
	}
	enabled := registerProviders(&setupEnv{dirs: d}, cfg, nil)
	enabled[provider.Claude] = false // Claude's usage is limit_sample and web_usage
	ctx, cancel := context.WithTimeout(ctx, providerUploadTimeout)
	defer cancel()
	giveUp := time.NewTimer(providerUploadTimeout + providerUploadGrace)
	defer giveUp.Stop()
	// Only the reads run off to the side: whatever a stuck CLI does, the hub flush that follows
	// waits no longer than this (a straggler is abandoned; tick is short-lived). What is read is
	// queued and saved here, never there: the process exits with an abandoned goroutine, and one
	// that was writing left its temporary file in the state folder.
	gather, timeout := tickGather, providerUploadTimeout
	done := make(chan []provider.Report, 1)
	go func() {
		done <- gather(ctx, enabled, provider.GatherOptions{Models: true, Usage: true, Timeout: timeout})
	}()
	select {
	case reps := <-done:
		if _, err := upload.Usage(o, reps); err != nil {
			errs = append(errs, err)
		}
	case <-giveUp.C:
		errs = append(errs, errors.New("provider usage read timed out"))
	}
	return errors.Join(errs...)
}
