package ingest

import (
	"context"
	"encoding/json"

	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/hub/usage"
	"github.com/mraj602/watchyard/internal/record"
)

// parseList reads a stored session_list record for session_listed; ok is false for one
// whose payload does not parse (a refold leaves it out).
func parseList(body []byte) (complete bool, items []store.ListedItem, ok bool) {
	var r struct {
		Payload record.SessionListPayload `json:"payload"`
	}
	if json.Unmarshal(body, &r) != nil {
		return false, nil, false
	}
	for _, raw := range r.Payload.Sessions {
		var it listItem
		if json.Unmarshal(raw, &it) != nil || it.SessionID == "" {
			continue
		}
		items = append(items, store.ListedItem{SessionID: it.SessionID, Status: it.Status, StartedAt: startedMS(it)})
	}
	return r.Payload.Complete, items, true
}

// startedMS is the start a list item reports, in ms; 0 or less when it gives none.
func startedMS(it listItem) int64 { return max(ms(usage.ParseTime(it.StartedAt)), 0) }

// ListedStep adds up to n more of the session_list records a migration found to
// session_listed, and says whether all are in. Until then a refold reads the records.
func ListedStep(ctx context.Context, st *store.Store, n int) (done bool, err error) {
	return st.ListedStep(ctx, n, parseList)
}
