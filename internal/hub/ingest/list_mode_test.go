package ingest_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/record"
)

// states.md 3: a list that says "busy" clears needs_permission in bypass mode only, folded one
// record at a time (the mode is read from the stored events) and refolded alike.
func TestBusyListAndPermissionMode(t *testing.T) {
	for mode, want := range map[string]string{"bypassPermissions": "working", "default": "needs_permission", "": "needs_permission"} {
		const id = "eeeeeeee-0000-4000-8000-000000000011"
		f := newFixture(t)
		m := "m_" + record.NewID(t0)
		d := f.device("laptop", m)
		f.now = t0.Add(time.Hour)
		ev := func(sec int, extra string) *record.Record {
			return hook(t, m, t0.Add(time.Duration(sec)*time.Second), `{"session_id":"`+id+`","cwd":"/w",`+extra+`}`)
		}
		list, err := record.NewSessionList(record.Meta{Machine: m, Slot: "~/.claude", Client: "wy/0.5.0", Now: t0.Add(time.Minute)},
			record.SessionListPayload{Complete: true, Source: "test", Sessions: []json.RawMessage{
				json.RawMessage(fmt.Sprintf(`{"pid":1,"sessionId":%q,"kind":"interactive","status":"busy"}`, id))}})
		if err != nil {
			t.Fatal(err)
		}
		f.ingest(d, ev(0, `"hook_event_name":"UserPromptSubmit","permission_mode":"`+mode+`"`))
		f.ingest(d, ev(5, `"hook_event_name":"Notification","notification_type":"permission_prompt"`))
		f.ingest(d, list)
		if got := f.session(id).State; got != want {
			t.Errorf("mode %q: %s, want %s", mode, got, want)
		}
		f.ingest(d, ev(2, `"hook_event_name":"SubagentStop"`)) // late: refolds
		if got := f.session(id).State; got != want {
			t.Errorf("mode %q refolded: %s, want %s", mode, got, want)
		}
	}
}
