package windows

import (
	"github.com/vivaui/viva/internal/platform"
	"testing"
)

func TestPlacementStateKeepsNormalOuterBoundsAcrossMixedDPI(t *testing.T) {
	displays := []placementDisplay{
		{bounds: rect{Right: 1920, Bottom: 1080}, work: rect{Right: 1920, Bottom: 1040}, scale: 1},
		{bounds: rect{Left: 1920, Right: 4480, Bottom: 1440}, work: rect{Left: 1920, Right: 4480, Bottom: 1400}, scale: 1.5},
	}
	pixels := rect{Left: 2460, Top: 75, Right: 3585, Bottom: 675}
	logical, index, err := placementLogicalRect(pixels, displays)
	if err != nil {
		t.Fatal(err)
	}
	if index != 1 || logical != (rect{Left: 2280, Top: 50, Right: 3030, Bottom: 450}) {
		t.Fatalf("logical=%+v monitor=%d", logical, index)
	}
	p := platform.WindowPlacement{X: 2280, Y: 50, Width: 750, Height: 400, PixelX: 2460, PixelY: 75, PixelWidth: 1125, PixelHeight: 600, Maximized: true, FullScreen: true}
	restored, index, err := placementRestoreRect(p, displays)
	if err != nil {
		t.Fatal(err)
	}
	if index != 1 || restored != pixels {
		t.Fatalf("restored=%+v monitor=%d", restored, index)
	}
	// Changing DPI keeps logical size at the same physical monitor origin.
	displays[1].scale = 2
	restored, _, err = placementRestoreRect(p, displays)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Left != 2460 || restored.Top != 75 || restored.Right-restored.Left != 1500 || restored.Bottom-restored.Top != 800 {
		t.Fatalf("changed DPI=%+v", restored)
	}
}

func TestPlacementStateAdjustsWorkspaceAndRemovedMonitor(t *testing.T) {
	info := monitorInfo{Monitor: rect{Left: -1920, Top: -100, Right: 0, Bottom: 980}, Work: rect{Left: -1880, Top: -70, Right: 0, Bottom: 980}}
	screen := rect{Left: -1800, Top: 20, Right: -900, Bottom: 620}
	workspace := placementWorkspaceRect(screen, info)
	if got := placementScreenRect(workspace, info); got != screen {
		t.Fatalf("workspace roundtrip=%+v", got)
	}
	displays := []placementDisplay{{bounds: rect{Right: 1366, Bottom: 768}, work: rect{Right: 1366, Bottom: 728}, scale: 1}}
	p := platform.WindowPlacement{Width: 1800, Height: 900, PixelX: -1900, PixelY: 100, PixelWidth: 1800, PixelHeight: 900}
	r, _, err := placementRestoreRect(p, displays)
	if err != nil {
		t.Fatal(err)
	}
	if !frameInside(displays[0].work, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top) {
		t.Fatalf("unreachable restored bounds=%+v", r)
	}
}

func TestPlacementStateLegacyWithoutPixelsCentersOnMixedDPI(t *testing.T) {
	displays := []placementDisplay{{bounds: rect{Right: 1920, Bottom: 1080}, work: rect{Right: 1920, Bottom: 1040}, scale: 1}, {bounds: rect{Left: 1920, Right: 4480, Bottom: 1440}, work: rect{Left: 1920, Right: 4480, Bottom: 1400}, scale: 2}}
	r, index, err := placementRestoreRect(platform.WindowPlacement{X: 2000, Y: 50, Width: 900, Height: 600}, displays)
	if err != nil {
		t.Fatal(err)
	}
	if index != 0 || r != (rect{Left: 510, Top: 220, Right: 1410, Bottom: 820}) {
		t.Fatalf("legacy=%+v monitor=%d", r, index)
	}
}

func TestPlacementStateFullscreenPreservesBothCoordinateSpacesWithoutMonitorReads(t *testing.T) {
	// The sentinel HWND must never reach Win32. Fullscreen owns its complete
	// pretransition snapshot even if that original mixed-DPI monitor is gone.
	p := platform.WindowPlacement{X: 2280, Y: 50, Width: 750, Height: 400, Maximized: true,
		PixelX: 2460, PixelY: 75, PixelWidth: 1125, PixelHeight: 600}
	s := &windowState{window: 1, fullscreenNormalPlacement: p}
	s.fullscreen.Store(true)
	w := &nativeWindow{state: s}
	got, err := w.Placement()
	p.FullScreen = true
	if err != nil || got != p {
		t.Fatalf("fullscreen snapshot=%+v, %v; want %+v", got, err, p)
	}
	got.Width = 1
	if s.fullscreenNormalPlacement.Width != 750 {
		t.Fatal("caller modified native fullscreen normal placement")
	}
}
