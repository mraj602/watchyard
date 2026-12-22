package hook

import (
	"encoding/json"
	"unicode/utf8"

	"github.com/mraj602/watchyard/internal/clientenv"
	"github.com/mraj602/watchyard/internal/identity"
	"github.com/mraj602/watchyard/internal/peers"
	"github.com/mraj602/watchyard/internal/record"
)

// maxSessionName is the most runes of a session's name a hook record carries.
const maxSessionName = 200

// nameDerived adds derived.session_name (record.md 4.1): the name Claude Code's session
// registry holds for the session (`-n`, `--name`, /rename or its own), when the payload has
// none, as in a headless session. Without it the hub knows the name only from the next
// session_list, and names the session after its folder until then. It reads the slot's
// small registry files, on the three events that open and close a turn only.
func nameDerived(env *clientenv.Env, payload []byte, d record.Derived) {
	var p struct {
		SessionID   string `json:"session_id"`
		Event       string `json:"hook_event_name"`
		SessionName string `json:"session_name"`
	}
	if json.Unmarshal(payload, &p) != nil || p.SessionID == "" || p.SessionName != "" {
		return
	}
	switch p.Event {
	case "SessionStart", "UserPromptSubmit", "Stop":
	default:
		return
	}
	for _, e := range peers.ReadRegistry(identity.OSFS{}, env.Slot) {
		if e.SessionID == p.SessionID && e.Name != "" {
			name := e.Name
			if utf8.RuneCountInString(name) > maxSessionName {
				name = string([]rune(name)[:maxSessionName])
			}
			d.Set("session_name", name)
			return
		}
	}
}
