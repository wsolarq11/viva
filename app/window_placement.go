package app

import (
	"fmt"
	"runtime"

	"github.com/vivaui/viva/internal/platform"
)

// WindowPlacement persists normal outer bounds, maximization and fullscreen.
// Width and Height are logical outer dimensions, unlike Config.Width and
// Window.Frame's client dimensions. Pixel fields are physical outer bounds.
// On Windows, logical origins use monitor-relative DIPs anchored at the
// smallest desktop scale; physical bounds disambiguate mixed-DPI monitors.
// The JSON representation is stable, including fullScreen and pixel fields.
type WindowPlacement = platform.WindowPlacement

// Placement reads the native normal placement even while maximized, minimized
// or fullscreen. Call on the event-loop thread, before allowing close. It does
// not save files. Unsupported hosts return ErrUnsupported instead of fabricating
// a placement from their current client frame. Windows is currently supported.
func (w *Window) Placement() (WindowPlacement, error) {
	if w == nil || w.closed.Load() {
		return WindowPlacement{}, fmt.Errorf("app: window is closed")
	}
	c, ok := w.control.(interface {
		Placement() (platform.WindowPlacement, error)
	})
	if !ok {
		return WindowPlacement{}, fmt.Errorf("%w: native window placement", ErrUnsupported)
	}
	return c.Placement()
}

func validatePlacement(p *WindowPlacement) error {
	if p == nil {
		return nil
	}
	if runtime.GOOS != "windows" {
		return fmt.Errorf("%w: native window placement", ErrUnsupported)
	}
	if p.Width <= 0 || p.Height <= 0 || p.Width > 32767 || p.Height > 32767 {
		return fmt.Errorf("app: invalid normal window dimensions")
	}
	if p.PixelWidth < 0 || p.PixelHeight < 0 || (p.PixelWidth == 0) != (p.PixelHeight == 0) {
		return fmt.Errorf("app: invalid physical window dimensions")
	}
	for _, v := range []int{p.X, p.Y, p.PixelX, p.PixelY} {
		if v < -1<<30 || v > 1<<30 {
			return fmt.Errorf("app: invalid window placement origin")
		}
	}
	if p.PixelWidth > 1<<20 || p.PixelHeight > 1<<20 {
		return fmt.Errorf("app: invalid physical window dimensions")
	}
	return nil
}
