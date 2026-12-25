package client

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/mraj602/watchyard/internal/outbox"
)

// A second bad record, at the very place the flusher probes first, must not block the good
// ones for good.
func TestTwoPoisonRecordsDoNotBlockTheQueue(t *testing.T) {
	ob := outbox.New(filepath.Join(t.TempDir(), "outbox"))
	ids := fill(t, ob, 30, "2026-10-12")
	bad := map[string]bool{ids[0]: true, ids[9]: true} // the first, and the newest of its batch
	h := newHub(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		for id := range bad {
			if bytes.Contains(raw, []byte(id)) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		h.serve(w, r)
	}))
	defer srv.Close()
	cl := &Client{BaseURL: srv.URL, Token: "tok", HTTP: &http.Client{Timeout: testHTTPTimeout, Transport: plainTransport{}}}
	o := opts(ob, cl, newClock())
	o.Force, o.MaxRecords = true, 10
	dropped := 0
	for run := 0; run < 5; run++ {
		res := Flush(context.Background(), o)
		dropped += res.Dropped
		if res.Drained {
			break
		}
	}
	var good []string
	for _, id := range ids {
		if !bad[id] {
			good = append(good, id)
		}
	}
	assertDelivered(t, h, good)
	if dropped != len(bad) {
		t.Fatalf("dropped %d, want the %d bad ones", dropped, len(bad))
	}
}

// plainTransport undoes the request's gzip, so the test server can look for ids.
type plainTransport struct{}

func (plainTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(zr)
		if err != nil {
			return nil, err
		}
		r = r.Clone(r.Context())
		r.Header.Del("Content-Encoding")
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
	}
	return http.DefaultTransport.RoundTrip(r)
}
