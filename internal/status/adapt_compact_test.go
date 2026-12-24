package status

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/state"
	"github.com/mraj602/watchyard/internal/record"
)

// add leaves out only inputs that cannot change the fold: over random histories, the kept
// inputs fold to the same session, history and all, as every input, at every step.
func TestAddKeepsTheFold(t *testing.T) {
	events := []state.Hook{
		{Name: "SessionStart", Source: "startup"}, {Name: "SessionStart", Source: "compact"},
		{Name: "UserPromptSubmit"}, {Name: "UserPromptSubmit", PeerPrompt: true},
		{Name: "PreToolUse", ToolName: "Bash"}, {Name: "PreToolUse", ToolName: "AskUserQuestion"},
		{Name: "PermissionRequest"}, {Name: "PermissionRequest", PermissionMode: state.BypassMode},
		{Name: "Notification", NotificationType: "idle_prompt"}, {Name: "Stop"}, {Name: "Stop", PeerWait: true},
		{Name: "StopFailure", Error: "rate_limit"}, {Name: "SessionEnd"},
	}
	statuses := []string{"busy", "idle", "waiting", ""}
	for seed := range uint64(4000) {
		rng := rand.New(rand.NewPCG(seed, 1))
		var kept Session
		var all []state.Input
		at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		status := "idle"
		for i := range 60 {
			// Short gaps cross state.MinMissAge both ways; some inputs share their time.
			at = at.Add(time.Duration(rng.IntN(5)) * 25 * time.Second)
			in := state.Input{ID: fmt.Sprintf("%04d", i), TS: at}
			switch n := rng.IntN(10); {
			case i == 0 && n < 5, i > 0 && n < 2:
				h := events[rng.IntN(len(events))]
				in.Hook = &h
			case i == 0 || n < 7:
				if rng.IntN(4) == 0 {
					status = statuses[rng.IntN(len(statuses))]
				}
				in.List = &state.ListObs{Complete: rng.IntN(5) > 0, Listed: true, Status: status}
			default:
				in.List = &state.ListObs{Complete: rng.IntN(5) > 0}
			}
			all = append(all, in)
			mayMiss := kept.add(in)
			want := state.Fold(all)
			if got := state.Fold(kept.Inputs); !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d, input %d: kept %d of %d inputs fold to\n%+v\nwant\n%+v", seed, i, len(kept.Inputs), len(all), got, want)
			}
			// When add says no further miss can matter, none does.
			if !mayMiss {
				more := append(all[:len(all):len(all)], state.Input{ID: "zz", TS: at.Add(time.Hour), List: &state.ListObs{Complete: true}})
				if !reflect.DeepEqual(state.Fold(more), want) {
					t.Fatalf("seed %d, input %d: add says a miss changes nothing, but it does", seed, i)
				}
			}
		}
	}
}

// A week of identical lists keeps a handful of inputs, and a session stays right through a
// move to another slot after its misses were counted out.
func TestAdaptKeepsFewListInputs(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	n := 0
	rec := func(kind, slot, payload string) *record.Record {
		n++
		at = at.Add(5 * time.Minute)
		return &record.Record{ID: fmt.Sprintf("%016d", n), Kind: kind, TS: record.FormatTime(at), Slot: slot, Payload: []byte(payload)}
	}
	list := func(slot string, complete bool, ids ...string) *record.Record {
		s := ""
		for i, id := range ids {
			if i > 0 {
				s += ","
			}
			s += `{"sessionId":"` + id + `","status":"idle"}`
		}
		return rec(record.KindSessionList, slot, fmt.Sprintf(`{"complete":%v,"sessions":[%s]}`, complete, s))
	}
	hook := func(slot, id, event string) *record.Record {
		return rec(record.KindHookEvent, slot, `{"session_id":"`+id+`","hook_event_name":"`+event+`"}`)
	}
	recs := []*record.Record{hook("a", "s", "UserPromptSubmit"), hook("a", "other", "UserPromptSubmit")}
	for range 500 {
		recs = append(recs, list("a", true, "s"))
	}
	// Another slot's incomplete list says nothing of a session of slot a.
	recs = append(recs, list("b", false, "s"))
	got := Adapt(recs)
	if f := state.Fold(got["s"].Inputs); f.State != state.Done || got["s"].Slot != "a" || !f.LastListedAt.Equal(at.Add(-5*time.Minute)) {
		t.Errorf("s: %s in %s, last listed %s", f.State, got["s"].Slot, f.LastListedAt)
	}
	if f := state.Fold(got["other"].Inputs); f.State != state.Gone {
		t.Errorf("other: %s, want gone", f.State)
	}
	if len(got["s"].Inputs) > 3 || len(got["other"].Inputs) > 3 {
		t.Errorf("kept %d and %d inputs", len(got["s"].Inputs), len(got["other"].Inputs))
	}
	// "other" comes back under slot b and goes from there.
	recs = append(recs, hook("b", "other", "UserPromptSubmit"), list("b", true), list("b", true))
	got = Adapt(recs)
	if f := state.Fold(got["other"].Inputs); f.State != state.Gone || got["other"].Slot != "b" || got["other"].MovedFrom != "a" {
		t.Errorf("other after its move: %s in %s from %s", f.State, got["other"].Slot, got["other"].MovedFrom)
	}
}
