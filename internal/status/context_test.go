package status

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/record"
)

// Contexts answers as Adapt's ContextPct does, whatever order the hook events, lists and
// samples of a session come in.
func TestContextsMatchAdapt(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ids := []string{"s0", "s1", "s2", "nobody"}
	for seed := range uint64(1500) {
		rng := rand.New(rand.NewPCG(seed, 2))
		dir := t.TempDir()
		var data []byte
		for i := range 12 {
			id := ids[rng.IntN(3)]
			r := &record.Record{V: 1, Machine: "m", Slot: "~/.claude",
				// Few times and unordered ids, so ties and late records both happen.
				ID: fmt.Sprintf("%02d%014d", rng.IntN(100), i), TS: record.FormatTime(base.Add(time.Duration(rng.IntN(6)) * time.Minute))}
			switch rng.IntN(8) {
			case 0:
				r.Kind, r.Payload = record.KindHookEvent, []byte(`{"session_id":"`+id+`","hook_event_name":"Stop"}`)
			case 1: // not a hook event anyone can read
				r.Kind, r.Payload = record.KindHookEvent, []byte(`{"session_id":"`+id+`","hook_event_name":5}`)
			case 2, 3:
				r.Kind = record.KindSessionList
				r.Payload = []byte(fmt.Sprintf(`{"complete":%v,"sessions":[{"sessionId":"%s","status":"idle"}]}`, rng.IntN(2) == 0, id))
			default:
				r.Kind, r.Payload = record.KindLimitSample, []byte(`{"session_id":"`+id+`"}`)
				r.Derived = record.Derived{}
				if rng.IntN(5) > 0 {
					r.Derived.Set("context_pct", float64(rng.IntN(100)))
				} else {
					r.Derived.Set("context_pct", nil)
				}
			}
			b, err := r.Encode()
			if err != nil {
				t.Fatal(err)
			}
			data = append(append(data, b...), '\n')
		}
		if err := os.WriteFile(filepath.Join(dir, "2026-12-01.jsonl"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		recs, err := Load(dir, base)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]float64{}
		for id, s := range Adapt(recs) {
			if s.ContextPct != nil {
				want[id] = *s.ContextPct
			}
		}
		c := NewContexts()
		for _, r := range recs {
			c.Add(r)
		}
		if got := c.Of(dir, base, ids); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: %v, Adapt says %v\n%s", seed, got, want, data)
		}
	}
}
