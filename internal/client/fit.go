package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// Fit is GET /v1/fit: the measurement per provider, model and task kind that the hub makes
// of the job outcomes of every machine, undecoded. It needs a read or write token.
func (c *Client) Fit(ctx context.Context, q url.Values) (json.RawMessage, error) {
	p := "/v1/fit"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	var out json.RawMessage
	return out, c.doJSON(ctx, http.MethodGet, p, nil, &out)
}
