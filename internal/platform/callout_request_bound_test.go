package platform

import (
	"context"
	"strings"
	"testing"
)

// endBoundDuringCallout makes the request's time bound end on cue: each
// request's bound is put on the returned channel, and the callout hook ends
// the one of the request that calls out.
func endBoundDuringCallout(t *testing.T, c *flowCalloutFixture) {
	t.Helper()
	bounds := make(chan context.CancelFunc, 8)
	old := boundRequest
	boundRequest = func(ctx context.Context) (context.Context, context.CancelFunc) {
		out, cancel := context.WithCancel(ctx)
		select {
		case bounds <- cancel:
		default:
		}
		return out, cancel
	}
	t.Cleanup(func() { boundRequest = old })
	c.setHook(func(int) error {
		// Only the request that calls out is open now; earlier ones have ended.
		for {
			select {
			case cancel := <-bounds:
				cancel()
			default:
				return nil
			}
		}
	})
	t.Cleanup(func() { c.setHook(nil) })
}

// TestFlowCalloutOutlivesRequestBound: a callout may run up to the callout
// limits (120 s), longer than the request's 15 s bound. A REST flow action
// that calls out runs on its own deadline (calloutContext, whose moves
// TestCalloutRunDeadline shows) when the request's bound ends in the callout,
// and answers as it would have.
func TestFlowCalloutOutlivesRequestBound(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "Echo1", echoFlow(1, ""), true)
	endBoundDuringCallout(t, c)
	code, rows := c.post(t, "Echo1", `{"inputs":[{"id":"ok"}]}`)
	if code != 200 || len(rows) != 1 || rows[0]["isSuccess"] != true || rowOutput(rows[0], "out") != "pong ok" {
		t.Fatalf("%d %v", code, rows)
	}
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
}

// TestScreenFlowCalloutOutlivesRequestBound: the same for a screen step
// that calls out; the run's busy mark is cleared after it.
func TestScreenFlowCalloutOutlivesRequestBound(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "EchoScreen", echoScreenFlow(""), true)
	r := c.startScreen(t, "EchoScreen", "one")
	id := r["id"].(string)
	endBoundDuringCallout(t, c)
	out := lvRequest(t, c.readFixture, "POST", savedRuns+"/"+id+"/next", nextBody(r, "abc"), 200).(map[string]any)
	if out["status"] != "running" || screenName(out) != "S2" || !strings.Contains(stringJSON(out["screen"]), "pong abc") {
		t.Fatal(out)
	}
	if n := c.unmarked(t, id); n != 1 {
		t.Fatal("the busy mark wasn't cleared")
	}
}
