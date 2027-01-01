package windows

import (
	"fmt"
	"math"
	"sort"
	"unsafe"

	"github.com/vivaui/viva/internal/platform"
)

// Placement uses WINDOWPLACEMENT's normal rectangle for zoomed/iconic windows.
// Fullscreen retains the placement the native transition captured on entry.
func (w *nativeWindow) Placement() (platform.WindowPlacement, error) {
	if w == nil || w.closed.Load() || w.state == nil || w.state.window == 0 {
		return platform.WindowPlacement{}, fmt.Errorf("windows: window is closed")
	}
	s := w.state
	if s.fullscreen.Load() {
		p := s.fullscreenNormalPlacement
		p.FullScreen = true
		return p, nil
	}
	p := windowPlacement{Length: uint32(unsafe.Sizeof(windowPlacement{}))}
	if ok, _, err := getWindowPlacement.Call(s.window, uintptr(unsafe.Pointer(&p))); ok == 0 {
		return platform.WindowPlacement{}, fmt.Errorf("windows: read placement: %w", err)
	}
	return s.normalPlacement(p)
}

// normalPlacement captures both coordinate spaces while the normal monitor is
// still present. Fullscreen never recomputes this snapshot on another display.
func (s *windowState) normalPlacement(p windowPlacement) (platform.WindowPlacement, error) {
	normal := p.Normal
	monitor, _, _ := monitorFromWindow.Call(s.window, monitorNearest)
	info, err := readMonitorInfo(monitor)
	if err != nil {
		return platform.WindowPlacement{}, err
	}
	if !s.iconic() && !s.zoomed() {
		if ok, _, err := getWindowRect.Call(s.window, uintptr(unsafe.Pointer(&normal))); ok == 0 {
			return platform.WindowPlacement{}, fmt.Errorf("windows: read outer bounds: %w", err)
		}
	} else {
		normal = placementScreenRect(normal, info.monitorInfo)
	}
	monitors, err := placementDisplays(s)
	if err != nil {
		return platform.WindowPlacement{}, err
	}
	logical, _, err := placementLogicalRect(normal, monitors)
	if err != nil {
		return platform.WindowPlacement{}, err
	}
	return platform.WindowPlacement{X: int(logical.Left), Y: int(logical.Top), Width: int(logical.Right - logical.Left), Height: int(logical.Bottom - logical.Top), Maximized: p.ShowCommand == 3 || p.ShowCommand == 2 && p.Flags&2 != 0, PixelX: int(normal.Left), PixelY: int(normal.Top), PixelWidth: int(normal.Right - normal.Left), PixelHeight: int(normal.Bottom - normal.Top)}, nil
}

type placementDisplay struct {
	bounds, work rect
	scale        float64
	handle       uintptr
	primary      bool
}

func placementDisplays(s *windowState) ([]placementDisplay, error) {
	handles, err := enumerateMonitorHandles()
	if err != nil {
		return nil, err
	}
	var displays []placementDisplay
	for _, h := range handles {
		info, err := readMonitorInfo(h)
		if err != nil {
			return nil, err
		}
		displays = append(displays, placementDisplay{bounds: info.Monitor, work: info.Work, scale: float64(s.monitorScale(h)), handle: h, primary: info.Flags&monitorInfoPrimary != 0})
	}
	if len(displays) == 0 {
		return nil, fmt.Errorf("windows: no placement monitors")
	}
	sort.SliceStable(displays, func(i, j int) bool { return displays[i].primary && !displays[j].primary })
	return displays, nil
}

func placementScreenRect(workspace rect, info monitorInfo) rect {
	dx, dy := info.Work.Left-info.Monitor.Left, info.Work.Top-info.Monitor.Top
	return rect{Left: workspace.Left + dx, Top: workspace.Top + dy, Right: workspace.Right + dx, Bottom: workspace.Bottom + dy}
}

func placementWorkspaceRect(screen rect, info monitorInfo) rect {
	dx, dy := info.Work.Left-info.Monitor.Left, info.Work.Top-info.Monitor.Top
	return rect{Left: screen.Left - dx, Top: screen.Top - dy, Right: screen.Right - dx, Bottom: screen.Bottom - dy}
}

func placementRound(v float64) int32 { return int32(math.Floor(v + 0.5)) }

func placementLogicalRect(p rect, displays []placementDisplay) (rect, int, error) {
	if len(displays) == 0 {
		return rect{}, 0, fmt.Errorf("windows: no placement monitors")
	}
	index := placementDisplayFor(p, displays)
	d := displays[index]
	minimum := d.scale
	for _, other := range displays {
		minimum = min(minimum, other.scale)
	}
	if minimum <= 0 || d.scale <= 0 {
		return rect{}, 0, fmt.Errorf("windows: invalid monitor scale")
	}
	x := placementRound(float64(d.bounds.Left)/minimum) + placementRound(float64(p.Left-d.bounds.Left)/d.scale)
	y := placementRound(float64(d.bounds.Top)/minimum) + placementRound(float64(p.Top-d.bounds.Top)/d.scale)
	w, h := placementRound(float64(p.Right-p.Left)/d.scale), placementRound(float64(p.Bottom-p.Top)/d.scale)
	return rect{Left: x, Top: y, Right: x + w, Bottom: y + h}, index, nil
}

func placementDisplayFor(p rect, displays []placementDisplay) int {
	best := 0
	largest := int64(-1)
	nearest := math.Inf(1)
	for i, d := range displays {
		w := max(int64(0), min(int64(p.Right), int64(d.bounds.Right))-max(int64(p.Left), int64(d.bounds.Left)))
		h := max(int64(0), min(int64(p.Bottom), int64(d.bounds.Bottom))-max(int64(p.Top), int64(d.bounds.Top)))
		dx := max(float64(d.bounds.Left)-float64(p.Right), max(0, float64(p.Left)-float64(d.bounds.Right)))
		dy := max(float64(d.bounds.Top)-float64(p.Bottom), max(0, float64(p.Top)-float64(d.bounds.Bottom)))
		distance := dx*dx + dy*dy
		if area := w * h; area > largest || area == largest && distance < nearest {
			best, largest, nearest = i, area, distance
		}
	}
	return best
}

func placementRestoreRect(p platform.WindowPlacement, displays []placementDisplay) (rect, int, error) {
	if len(displays) == 0 {
		return rect{}, 0, fmt.Errorf("windows: no placement monitors")
	}
	pixels := rect{Left: int32(p.PixelX), Top: int32(p.PixelY), Right: int32(p.PixelX + p.PixelWidth), Bottom: int32(p.PixelY + p.PixelHeight)}
	index := 0
	if p.PixelWidth > 0 && p.PixelHeight > 0 {
		index = placementDisplayFor(pixels, displays)
	} else {
		// Without physical coordinates a mixed-DPI legacy rectangle is ambiguous;
		// keep its size and use the primary/nearest available work area.
		uniform := true
		for _, d := range displays {
			if d.scale != displays[0].scale {
				uniform = false
			}
		}
		if uniform {
			scale := displays[0].scale
			pixels = rect{Left: placementRound(float64(p.X) * scale), Top: placementRound(float64(p.Y) * scale)}
			pixels.Right = pixels.Left + placementRound(float64(p.Width)*scale)
			pixels.Bottom = pixels.Top + placementRound(float64(p.Height)*scale)
			index = placementDisplayFor(pixels, displays)
		} else {
			d := displays[0]
			pixels.Left, pixels.Top, _, _ = centeredFrame(d.work, placementRound(float64(p.Width)*d.scale), placementRound(float64(p.Height)*d.scale))
		}
	}
	d := displays[index]
	width, height := placementRound(float64(p.Width)*d.scale), placementRound(float64(p.Height)*d.scale)
	x, y, width, height := placedFrame(d.work, pixels.Left, pixels.Top, width, height)
	return rect{Left: x, Top: y, Right: x + width, Bottom: y + height}, index, nil
}

func (s *windowState) restorePlacement(p platform.WindowPlacement) error {
	displays, err := placementDisplays(s)
	if err != nil {
		return err
	}
	normal, index, err := placementRestoreRect(p, displays)
	if err != nil {
		return err
	}
	info, err := readMonitorInfo(displays[index].handle)
	if err != nil {
		return err
	}
	placement := windowPlacement{Length: uint32(unsafe.Sizeof(windowPlacement{})), ShowCommand: 0, Normal: placementWorkspaceRect(normal, info.monitorInfo)}
	s.suppressDPIReposition = true
	defer func() { s.suppressDPIReposition = false }()
	if ok, _, err := setWindowPlacement.Call(s.window, uintptr(unsafe.Pointer(&placement))); ok == 0 {
		return fmt.Errorf("windows: restore placement: %w", err)
	}
	return nil
}
