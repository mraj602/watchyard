package grokcli

import (
	"context"
	"testing"
)

func TestPlanUsage(t *testing.T) {
	ctx := context.Background()
	p, err := PlanUsage(ctx, fake(t, `echo "Error: grok usage can't show your plan's usage here yet. Run /usage inside grok instead." >&2; exit 1`), nil)
	if err != nil || p.Available || p.Note != "grok usage can't show your plan's usage here yet. Run /usage inside grok instead." {
		t.Fatalf("shell route %+v %v", p, err)
	}
	p, err = PlanUsage(ctx, fake(t, `echo "Error: no service" >&2; exit 1`), nil)
	if err == nil || err.Error() != "no service" || p.Available || p.Note != "no service" {
		t.Fatalf("failure %+v %v", p, err)
	}
	p, err = PlanUsage(ctx, fake(t, `echo '{"a": 1}'`), nil)
	if err != nil || !p.Available || p.Text != `{"a":1}` {
		t.Fatalf("json %+v %v", p, err)
	}
	p, err = PlanUsage(ctx, fake(t, `echo "  Usage limits are managed by your team.  "`), nil)
	if err != nil || !p.Available || p.Text != "Usage limits are managed by your team." {
		t.Fatalf("text %+v %v", p, err)
	}
}
