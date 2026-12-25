package api_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/auth"
)

// openRoutes are the operations that take no bearer or cookie: each checks its own
// credential (a code, a challenge signature, an action token) or gives nothing away. A new
// entry here is a decision, not a default.
var openRoutes = []string{
	"GET /health", "GET /v1/link", "POST /v1/actions/{token}", "POST /v1/link/poll", "POST /v1/pair/claim",
	"POST /v1/session/login", "POST /v1/session/logout", "POST /v1/session/owner",
}

// Every route, asked by every kind of credential, lets in exactly the scopes of the route
// table (which TestEveryAPIPathIsRouted holds equal to api.yaml): 401 without a live token,
// 403 without one of the scopes, and neither of the two with one.
func TestEveryRouteWithEveryScope(t *testing.T) {
	testPepperPath(t)
	h := startHub(t, "")
	// A new token for each request: DELETE /v1/devices/self ends the one that asks.
	bearer := func(kind string) func() (string, []string) {
		return func() (string, []string) {
			scopes, _ := auth.ScopesFor(kind)
			return h.token(kind), scopes
		}
	}
	callers := []struct {
		name string
		get  func() (token string, scopes []string)
	}{
		{"no token", func() (string, []string) { return "", nil }},
		{"unknown token", func() (string, []string) { return "wy_p_" + strings.Repeat("0", 43), nil }},
		{"revoked token", func() (string, []string) {
			tok := h.token("desktop")
			devs, err := auth.Find(context.Background(), h.st, auth.Hint(tok))
			if err != nil || len(devs) != 1 {
				t.Fatalf("find: %v %v", devs, err)
			}
			if err := auth.Revoke(context.Background(), h.st, devs[0].ID); err != nil {
				t.Fatal(err)
			}
			return tok, nil
		}},
		{"machine", bearer("machine")},
		{"desktop", bearer("desktop")},
		{"phone", bearer("phone")},
		{"browser", bearer("browser")},
		{"board sign-in", func() (string, []string) {
			req, _ := http.NewRequest("POST", h.http.URL+"/v1/session/login", strings.NewReader(`{"token":"`+h.token("phone")+`"}`))
			req.Header.Set("Content-Type", "application/json")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			for _, c := range res.Cookies() {
				if c.Name == auth.CookieName {
					return c.Value, []string{"read"}
				}
			}
			t.Fatalf("login: %d, no cookie", res.StatusCode)
			return "", nil
		}},
		{"owner session", func() (string, []string) {
			return ownerSessionToken(t, h.st).Token, auth.OwnerSessionScopes
		}},
	}
	fill := strings.NewReplacer("{id}", "self", "{seat}", "x", "{report}", "daily", "{kind}", "ntfy", "{token}", "x")
	var open []string
	for _, rt := range h.srv.Routes() {
		key := rt.Method + " " + rt.Path
		if rt.Reserved {
			continue
		}
		if len(rt.Scopes) == 0 {
			open = append(open, key)
			continue
		}
		for _, c := range callers {
			tok, scopes := c.get()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			req, _ := http.NewRequestWithContext(ctx, rt.Method, h.http.URL+fill.Replace(rt.Path), strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			if tok != "" {
				req.Header.Set("Authorization", "Bearer "+tok)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				cancel()
				t.Fatalf("%s as %s: %v", key, c.name, err)
			}
			res.Body.Close() // the status is all that matters (the stream never ends)
			cancel()
			allowed := slices.ContainsFunc(scopes, func(s string) bool { return slices.Contains(rt.Scopes, s) })
			switch code := res.StatusCode; {
			case scopes == nil && code != http.StatusUnauthorized:
				t.Errorf("%s as %s: %d, want 401", key, c.name, code)
			case scopes != nil && !allowed && code != http.StatusForbidden:
				t.Errorf("%s as %s: %d, want 403", key, c.name, code)
			case allowed && (code == http.StatusUnauthorized || code == http.StatusForbidden):
				t.Errorf("%s as %s: %d, but it has one of %v", key, c.name, code, rt.Scopes)
			}
		}
	}
	slices.Sort(open)
	if !slices.Equal(open, openRoutes) {
		t.Errorf("routes without scopes: %q, want %q", open, openRoutes)
	}
}
