package mover

import (
	"encoding/json"
	"os"
	"time"
)

// KeptPin is a pin Watchyard keeps for a session it moved (setup.md 8.6, Pinned sessions):
// Claude Code's pin stayed on the old account's list, which Watchyard never writes.
type KeptPin struct {
	// Session is the id it runs under now; Dir the config folder it moved to.
	Session string    `json:"session_id"`
	Dir     string    `json:"dir"`
	At      time.Time `json:"at"`
}

// KeptPinGrace: a kept pin whose session is not running is dropped this long after its move
// (a moved session takes a while to register).
const KeptPinGrace = 15 * time.Minute

// KeptPins reads <state>/move/kept-pins.json.
func (s State) KeptPins() []KeptPin {
	var out []KeptPin
	if b, err := os.ReadFile(s.path("kept-pins.json")); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// SaveKeptPins replaces the kept pins.
func (s State) SaveKeptPins(ps []KeptPin) error {
	if ps == nil {
		ps = []KeptPin{}
	}
	return s.write(s.path("kept-pins.json"), ps)
}
