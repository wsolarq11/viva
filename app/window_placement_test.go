package app

import (
	"encoding/json"
	"errors"
	"github.com/vivaui/viva/gfx"
	"runtime"
	"testing"
)

type placementControl struct{ value WindowPlacement }

func (*placementControl) Close()                                {}
func (*placementControl) Hide()                                 {}
func (*placementControl) Show()                                 {}
func (*placementControl) Frame() (gfx.Rect, bool)               { return gfx.Rect{Width: 1920, Height: 1040}, true }
func (c *placementControl) Placement() (WindowPlacement, error) { return c.value, nil }

func TestPlacementStateJSONRetainsNormalPhysicalAndFullscreenFields(t *testing.T) {
	const previous = `{"x":2280,"y":50,"width":750,"height":400,"maximized":true,"fullScreen":true,"pixelX":2460,"pixelY":75,"pixelWidth":1125,"pixelHeight":600}`
	var before WindowPlacement
	if err := json.Unmarshal([]byte(previous), &before); err != nil {
		t.Fatal(err)
	}
	w := &Window{control: &placementControl{value: before}}
	after, err := w.Placement()
	if err != nil {
		t.Fatal(err)
	}
	if after != before || after.Width == 1920 {
		t.Fatalf("normal placement replaced by maximized client: %+v", after)
	}
	encoded, err := json.Marshal(after)
	if err != nil {
		t.Fatal(err)
	}
	var roundtrip WindowPlacement
	if err := json.Unmarshal(encoded, &roundtrip); err != nil {
		t.Fatal(err)
	}
	if roundtrip != before {
		t.Fatalf("old-new-old=%+v want %+v", roundtrip, before)
	}
}

func TestPlacementStateConfigCopiesCompleteNormalBounds(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("native placement is currently Windows-only")
	}
	p := WindowPlacement{X: 40, Y: 50, Width: 900, Height: 600, Maximized: true, FullScreen: true, PixelX: 60, PixelY: 75, PixelWidth: 1350, PixelHeight: 900}
	c, err := (Config{Placement: &p}).normalize()
	if err != nil {
		t.Fatal(err)
	}
	if c.Placement == &p || *c.Placement != p || !c.Maximized {
		t.Fatalf("normalized placement=%+v", c.Placement)
	}
	p.Width = 500
	if c.Placement.Width != 900 {
		t.Fatal("caller mutation changed retained placement")
	}
	if _, err := (Config{Placement: &p, WindowMode: WindowPanel}).normalize(); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("transient placement err=%v", err)
	}
	for _, bad := range []WindowPlacement{{Width: 0, Height: 600}, {Width: 900, Height: 600, PixelWidth: 100}, {Width: 900, Height: 600, PixelHeight: -1}} {
		if _, err := (Config{Placement: &bad}).normalize(); err == nil {
			t.Fatalf("accepted invalid placement=%+v", bad)
		}
	}
}
