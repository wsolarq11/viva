package gfx

import "testing"

func TestReplayPreservesSearchPurpose(t *testing.T) {
	var canvas Canvas
	canvas.KeepPrevious(true)
	var span Span
	paintPage(&canvas, 0, func(c *Canvas) {
		from := c.Mark()
		c.HitWithOptions(Item(1), Rect{Width: 100, Height: 32}, "Find", HitOptions{Role: RoleTextField, Search: true})
		span = c.SpanSince(from)
	})
	paintPage(&canvas, 0, func(c *Canvas) {
		if _, ok := c.ReplayAt(span, 0, 10); !ok {
			t.Fatal("replay failed")
		}
	})
	if hits := canvas.Hits(); len(hits) != 2 || hits[0].ID != Item(1) || !hits[0].Search || hits[0].Role != RoleTextField || hits[1].Search {
		t.Fatalf("replayed search=%+v", hits)
	}
}
