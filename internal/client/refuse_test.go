package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/outbox"
)

// A hub or proxy that answers 400 to everything must not cost a record, however long it lasts:
// the flusher keeps them all, backs off and says "hub refuses records".
func TestHubThatRefusesEverythingKeepsTheOutbox(t *testing.T) {
	ob := outbox.New(filepath.Join(t.TempDir(), "outbox"))
	fill(t, ob, 30, "2026-10-12")
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":"nope","code":"bad_request"}`)
	}))
	defer srv.Close()
	cl := &Client{BaseURL: srv.URL, Token: "tok", HTTP: &http.Client{Timeout: testHTTPTimeout}}
	clk := newClock()

	var dropped int
	for run := 0; run < 5; run++ {
		o := opts(ob, cl, clk)
		o.Force = true // ignore the stored backoff: simulate many triggers
		res := Flush(context.Background(), o)
		dropped += res.Dropped
		clk.t = clk.t.Add(2 * time.Hour)
	}
	if dropped != 0 {
		t.Fatalf("dropped %d records of a hub that refuses everything", dropped)
	}
	b, err := ob.Read(ob.ReadCursor(), 100, 1<<20)
	if err != nil || len(b.Items) != 30 {
		t.Fatalf("outbox drained: %d items left (%v)", len(b.Items), err)
	}
	st := ReadStatus(ob.Dir)
	if !st.RefusesRecords || st.OK || st.Error == "" {
		t.Errorf("status = %+v, want refuses_records", st)
	}
	if c := ob.ReadCursor(); c.RetryAfter == "" || c.Failures == 0 {
		t.Errorf("no backoff stored: %+v", c)
	}
}

// A truly bad record among good ones is still dropped, however often that happens, because
// the hub accepts the others in the same run.
func TestPoisonRecordsAmongGoodOnesStillDropped(t *testing.T) {
	ob := outbox.New(filepath.Join(t.TempDir(), "outbox"))
	ids := fill(t, ob, 40, "2026-10-12")
	h := newHub(t)
	h.poison = ids[0] // the very first record: lone on the first attempt, nothing earlier in the run
	clk := newClock()
	res := Flush(context.Background(), opts(ob, h.client(), clk))
	if res.Err != nil || !res.Drained || res.Dropped != 1 {
		t.Fatalf("%+v", res)
	}
}

// With one record queued there is nothing to probe the hub with: the record waits, and goes
// to rejected.jsonl once another record shows that the hub takes records.
func TestLonePoisonRecordWaitsForAProbe(t *testing.T) {
	ob := outbox.New(filepath.Join(t.TempDir(), "outbox"))
	bad := fill(t, ob, 1, "2026-10-12")
	h := newHub(t)
	h.poison = bad[0]
	clk := newClock()
	o := opts(ob, h.client(), clk)
	o.Force = true
	if res := Flush(context.Background(), o); res.Dropped != 0 || res.Err == nil {
		t.Fatalf("%+v", res)
	}
	good := []string{rid(1)}
	addSpill(t, ob, "1-PROBE", good[0])
	if res := Flush(context.Background(), o); res.Dropped != 1 || !res.Drained || res.Err != nil {
		t.Fatalf("%+v", res)
	}
	assertDelivered(t, h, good)
}

// An outage that starts after the hub accepted records, or ends between a refusal and the
// probe, costs nothing: every lone refusal is proved again.
func TestRefusingSpellCostsNoRecord(t *testing.T) {
	for _, spell := range []struct{ from, to int32 }{{2, 1000}, {1, 6}} {
		ob := outbox.New(filepath.Join(t.TempDir(), "outbox"))
		ids := fill(t, ob, 30, "2026-10-12")
		h := newHub(t)
		var n atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if i := n.Add(1); i >= spell.from && i < spell.to {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			h.serve(w, r)
		}))
		cl := &Client{BaseURL: srv.URL, Token: "tok", HTTP: &http.Client{Timeout: testHTTPTimeout}}
		o := opts(ob, cl, newClock())
		o.Force, o.MaxRecords = true, 8
		res := Flush(context.Background(), o)
		if res.Dropped != 0 {
			t.Fatalf("spell %+v: dropped %d: %+v", spell, res.Dropped, res)
		}
		spell.to = 0
		if res = Flush(context.Background(), o); res.Dropped != 0 || !res.Drained {
			t.Fatalf("spell %+v: %+v", spell, res)
		}
		assertDelivered(t, h, ids)
		srv.Close()
	}
}
