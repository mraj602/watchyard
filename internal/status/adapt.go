package status

import (
	"bytes"
	"encoding/json"
	"sort"
	"time"

	"github.com/mraj602/watchyard/internal/hub/state"
	"github.com/mraj602/watchyard/internal/record"
)

// Session is everything the local view learned about one session id, before folding.
type Session struct {
	ID   string
	Slot string
	Seat *record.Seat
	// MovedFrom is the slot the session ran in before it was resumed in Slot (identity.md
	// 5.3), "" when it never moved.
	MovedFrom string
	Cwd       string // newest known cwd, as written in the record (not ~-normalised)
	Inputs    []state.Input
	// LastAt is the newest input's time, one that add left out of Inputs included.
	LastAt     time.Time
	ContextPct *float64
	contextAt  time.Time
	// What add keeps of the inputs so far: the newest hook event's time and the complete
	// lists that have counted as a miss since it or since a list that had the session.
	lastHook time.Time
	misses   int
}

// add appends in, a hook or a list input newer than every input so far, unless it cannot
// change what state.Fold makes of the session (TestAddKeepsTheFold). It reports whether a
// later list without the session could still change that.
//
// Every list of a slot says something about every session ever seen there, so a week of
// five-minute lists is millions of inputs, nearly all of them no news:
//   - a list without the session does nothing when it is incomplete or within
//     state.MinMissAge of the last event, and nothing after state.GoneMisses counting ones
//     (states.md 5);
//   - of lists that have it, one like the two before only moves LastListedAt, so it takes the
//     place of the one before it.
func (s *Session) add(in state.Input) (mayMiss bool) {
	s.LastAt = in.TS
	l := in.List
	switch {
	case l == nil:
		s.lastHook, s.misses = in.TS, 0
	case !l.Listed:
		if !l.Complete || (!s.lastHook.IsZero() && in.TS.Sub(s.lastHook) < state.MinMissAge) {
			return s.misses < state.GoneMisses
		}
		if s.misses >= state.GoneMisses {
			return false
		}
		s.misses++
	default:
		s.misses = 0
		if n := len(s.Inputs); n >= 2 && sameListing(s.Inputs[n-1].List, l) && sameListing(s.Inputs[n-2].List, l) {
			s.Inputs[n-1] = in
			return true
		}
	}
	s.Inputs = append(s.Inputs, in)
	return s.misses < state.GoneMisses
}

func sameListing(a, b *state.ListObs) bool { return a != nil && *a == *b }

// Adapt turns outbox records into one state.Input stream per session. It is the only place
// that knows both record and hub/state (hub/state itself never imports record).
//
//   - hook_event -> a state.Hook input for payload.session_id (derived.last_message and
//     derived.question feed the question detector).
//   - session_list -> one state.ListObs input per session of that slot that was known
//     before the list: listed (with its status) or missing. A complete list that omits a
//     session is what makes it gone. Sessions only ever seen in a list also get a stream.
//   - limit_sample -> the session's context percentage (derived.context_pct), newest wins.
//
// Records may come in any order; they are applied in (ts, id) order.
func Adapt(recs []*record.Record) map[string]*Session {
	type stamped struct {
		r  *record.Record
		ts time.Time
	}
	list := make([]stamped, 0, len(recs))
	for _, r := range recs {
		if t, err := r.Time(); err == nil {
			list = append(list, stamped{r, t})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].ts.Equal(list[j].ts) {
			return list[i].ts.Before(list[j].ts)
		}
		return list[i].r.ID < list[j].r.ID
	})

	sessions := map[string]*Session{}
	// bySlot: the sessions of each slot that a list without them can still change.
	bySlot := map[string]map[string]*Session{}
	watch := func(s *Session) {
		m := bySlot[s.Slot]
		if m == nil {
			m = map[string]*Session{}
			bySlot[s.Slot] = m
		}
		m[s.ID] = s
	}
	get := func(id, slot string, seat *record.Seat) *Session {
		s, ok := sessions[id]
		if !ok {
			s = &Session{ID: id, Slot: slot}
			sessions[id] = s
		}
		if s.Seat == nil && seat != nil {
			s.Seat = seat // the first record that names a seat decides (identity.md 5.3)
		}
		return s
	}
	// move re-attributes a session that shows up live in another slot (a hook event, or a
	// complete session_list that lists it): it was resumed with another config folder, so it
	// now belongs to that slot and its seat (identity.md 5.3). Records are applied in time
	// order, so a live record from another slot is newer than everything seen before; the old
	// slot's lists no longer count it as missing.
	move := func(s *Session, slot string, seat *record.Seat) {
		if slot == "" || s.Slot == slot {
			return
		}
		delete(bySlot[s.Slot], s.ID)
		s.MovedFrom, s.Slot = s.Slot, slot
		if seat != nil {
			s.Seat = seat
		}
	}

	lastList := map[string]*sessionList{} // slot -> its newest list as decoded
	for _, it := range list {
		r := it.r
		switch r.Kind {
		case record.KindHookEvent:
			var p struct {
				SessionID string `json:"session_id"`
				Cwd       string `json:"cwd"`
			}
			if json.Unmarshal(r.Payload, &p) != nil || p.SessionID == "" {
				continue
			}
			in, err := state.HookInput(r.ID, it.ts, r.Payload, derivedString(r, "last_message"))
			if err != nil {
				continue
			}
			if q := derivedString(r, "question"); q != nil {
				in.Hook.Question = *q
			}
			in.Hook.PeerFacts(r.Derived)
			s := get(p.SessionID, r.Slot, r.Seat)
			move(s, r.Slot, r.Seat)
			if p.Cwd != "" {
				s.Cwd = p.Cwd
			}
			s.add(in)
			watch(s)

		case record.KindLimitSample:
			var p struct {
				SessionID string `json:"session_id"`
			}
			if json.Unmarshal(r.Payload, &p) != nil || p.SessionID == "" {
				continue
			}
			s, ok := sessions[p.SessionID]
			if !ok {
				continue // no hook record for it (yet): nothing to attach the number to
			}
			if pct := derivedFloat(r, "context_pct"); pct != nil && it.ts.After(s.contextAt) {
				s.ContextPct, s.contextAt = pct, it.ts
			}

		case record.KindSessionList:
			// Most lists repeat their slot's last one byte for byte: decode it once.
			l := lastList[r.Slot]
			if l == nil || !bytes.Equal(l.payload, r.Payload) {
				if l = decodeList(r); l == nil {
					continue
				}
				lastList[r.Slot] = l
			}
			complete, in, order := l.complete, l.in, l.order
			for _, id := range order {
				s := get(id, r.Slot, r.Seat)
				if complete {
					move(s, r.Slot, r.Seat)
				}
				if s.Cwd == "" {
					s.Cwd = in[id].cwd
				}
			}
			// The sessions in the list first: they are watched again from here.
			for _, id := range order {
				x := sessions[id]
				if x.Slot != r.Slot {
					continue // an incomplete list of another slot says nothing about it
				}
				x.add(state.Input{ID: r.ID, TS: it.ts, List: &state.ListObs{Complete: complete, Listed: true, Status: in[id].status}})
				watch(x)
			}
			// One ListObs serves every session the list leaves out.
			miss := &state.ListObs{Complete: complete}
			for id, x := range bySlot[r.Slot] {
				if _, ok := in[id]; !ok && !x.add(state.Input{ID: r.ID, TS: it.ts, List: miss}) {
					delete(bySlot[r.Slot], id)
				}
			}
		}
	}
	return sessions
}

// sessionList is a session_list payload as Adapt reads it: record.SessionListPayload without
// its second pass for unknown fields.
type sessionList struct {
	payload  []byte
	complete bool
	in       map[string]listed // by session id; the last entry of an id wins
	order    []string          // the ids, in the order first listed
}

type listed struct{ status, cwd string }

// decodeList returns nil for a payload that is not a list.
func decodeList(r *record.Record) *sessionList {
	var p struct {
		Complete bool              `json:"complete"`
		Sessions []json.RawMessage `json:"sessions"`
	}
	if r.DecodePayload(&p) != nil {
		return nil
	}
	l := &sessionList{payload: r.Payload, complete: p.Complete, in: map[string]listed{}}
	for _, raw := range p.Sessions {
		var x struct {
			SessionID string `json:"sessionId"`
			Cwd       string `json:"cwd"`
			Status    string `json:"status"`
		}
		if json.Unmarshal(raw, &x) != nil || x.SessionID == "" {
			continue
		}
		if _, dup := l.in[x.SessionID]; !dup {
			l.order = append(l.order, x.SessionID)
		}
		l.in[x.SessionID] = listed{x.Status, x.Cwd}
	}
	return l
}

func derivedString(r *record.Record, key string) *string {
	raw, ok := r.Derived[key]
	if !ok {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	return &s
}

func derivedFloat(r *record.Record, key string) *float64 {
	raw, ok := r.Derived[key]
	if !ok {
		return nil
	}
	var f *float64
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	return f
}
