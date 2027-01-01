package components

import (
	"errors"
	"math"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/internal/platform"
)

// Reproduce the real form's position and 125% Windows display scale. Geometry
// near the origin can pass while fractional-size snapping shifts this glyph.
func TestCheckboxCheckIsCenteredInWindowsPixels(t *testing.T) {
	theme := gfx.LightTheme()
	const scale = 1.25
	var box gfx.Rect
	session, err := headless.Open(app.Config{
		Title: "Checkbox centering", Width: 512, Height: 640,
		ClearColor: app.Color{Red: 1, Alpha: 1},
		Paint: func(canvas *gfx.Canvas, _ gfx.Size) {
			BeginCheckbox(canvas, theme, gfx.Item(1), gfx.Rect{X: 458, Y: 602}, true).Paint()
			box = canvas.Rectangles()[0].Bounds
		},
	}, nil, headless.Options{Scale: scale})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	pixels, err := session.Image()
	if errors.Is(err, headless.ErrNoRenderer) || errors.Is(err, platform.ErrNoGraphics) {
		t.Skipf("no offscreen renderer: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	// Measure the actual themed box: its default extent is 14 logical pixels.
	// The clear color is red, so only the white check has green/blue coverage.
	left, top := int(math.Round(float64(box.X*scale))), int(math.Round(float64(box.Y*scale)))
	width, height := int(math.Round(float64(box.Width*scale))), int(math.Round(float64(box.Height*scale)))
	least, greatest := top+height, -1
	for y := top; y < top+height; y++ {
		for x := left; x < left+width; x++ {
			color := pixels.RGBAAt(x, y)
			if color.G > 180 && color.B > 180 {
				least, greatest = min(least, y), max(greatest, y)
			}
		}
	}
	if greatest < 0 {
		t.Fatal("no visible check pixels")
	}
	want := float64(top) + float64(height)/2
	if center := float64(least+greatest+1) / 2; math.Abs(center-want) > 0.5 {
		t.Fatalf("visible check spans rows %d..%d, center %g; checkbox center is %g", least, greatest, center, want)
	}
}
