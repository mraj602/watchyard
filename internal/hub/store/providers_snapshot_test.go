package store

import (
	"context"
	"testing"
)

func TestSeatProviderSnapshotKeepsLinkAndModels(t *testing.T) {
	s := openTest(t, t.TempDir())
	ctx := context.Background()
	err := s.Write(ctx, func(tx *Tx) error {
		if _, err := tx.exec(`INSERT INTO account (uuid, email, first_seen, last_seen) VALUES ('acct-1', 'a@example.com', 1, 1)`); err != nil {
			return err
		}
		if _, err := tx.exec(`INSERT INTO org (uuid, first_seen, last_seen) VALUES ('org-1', 1, 1)`); err != nil {
			return err
		}
		if _, err := tx.exec(`INSERT INTO seat (id, account_uuid, org_uuid, label, created_at) VALUES ('seat_1', 'acct-1', 'org-1', 'x', 1)`); err != nil {
			return err
		}
		if _, err := tx.SeatProviderSnapshot("seat_1", ProviderSnapshot{OpenURL: "https://e.test/u", Models: []byte(`[{"id":"m"}]`), Reading: []byte(`{"n":1}`), At: 10}); err != nil {
			return err
		}
		_, err := tx.SeatProviderSnapshot("seat_1", ProviderSnapshot{Reading: []byte(`{"n":2}`), At: 20})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var url, models, reading string
	if err := s.R().QueryRow(`SELECT open_url, models_json, reading_json FROM seat WHERE id='seat_1'`).Scan(&url, &models, &reading); err != nil {
		t.Fatal(err)
	}
	if url != "https://e.test/u" || models != `[{"id":"m"}]` || reading != `{"n":2}` {
		t.Fatalf("%q %q %q", url, models, reading)
	}
}
