package app

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/internal/frametrace"
	"github.com/vivaui/viva/internal/platform"
	"testing"
)

func TestSearchPurposeReachesNativeAccessibility(t *testing.T) {
	var canvas gfx.Canvas
	search := true
	config := Config{Width: 200, Height: 100, Paint: func(c *gfx.Canvas, size gfx.Size) {
		c.HitWithOptions(gfx.Item(1), gfx.Rect{Width: size.Width, Height: size.Height}, "Find", gfx.HitOptions{Role: gfx.RoleTextField, Value: "needle", Hint: "Filter results", Search: search})
	}}
	p := newTestPainter(t, &canvas, config)
	node := p.accessibility[0]
	if !node.Search || node.Role != platform.A11yRoleTextField || node.Value != "needle" || !node.Patterns().Has(platform.PatternText|platform.PatternValue) {
		t.Fatalf("native node=%+v", node)
	}
	search = false
	frame, err := p.repaint(frametrace.Invalidate)
	if err != nil {
		t.Fatal(err)
	}
	if frame.Accessibility[0].Search || platform.DiffAccessibility(node, frame.Accessibility[0])&platform.ChangedSearch == 0 {
		t.Fatal("search purpose change was lost")
	}
}
