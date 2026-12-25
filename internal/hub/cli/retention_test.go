package cli

import (
	"bytes"
	"context"
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/hub/store/storetest"
)

// Retention deletes nothing until it is set, takes no less than 30 days, and then prunes.
func TestRetention(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "hub.db")
	st, err := storetest.Open(ctx, db, store.Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Write(ctx, func(tx *store.Tx) error {
		return tx.MergeTokenRow(store.TokenRowIn{Key: "old", SessionID: "s", RecordID: "r", TS: 1, Input: 1})
	}); err != nil {
		t.Fatal(err)
	}
	rows := func() (n int) {
		if err := st.R().QueryRow(`SELECT count(*) FROM token_row`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	lg := log.New(io.Discard, "", 0)
	applyRetention(ctx, st, time.Now(), lg)
	if rows() != 1 {
		t.Fatal("unset retention deleted a row")
	}
	var out, errs bytes.Buffer
	if err := retention([]string{"--db", db, "7d"}, &out, &errs); err == nil {
		t.Fatal("7d was accepted")
	}
	if err := retention([]string{"--db", db, "90d"}, &out, &errs); err != nil || !strings.Contains(out.String(), "older than 90d") {
		t.Fatal(err, out.String(), errs.String())
	}
	applyRetention(ctx, st, time.Now(), lg)
	if rows() != 0 {
		t.Fatal("90d retention kept a row from 1970")
	}
}
