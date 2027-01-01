package platform

// WindowPlacement is the normal outer window rectangle, not the client frame.
// Pixel fields preserve the target monitor when logical desktop spaces differ.
type WindowPlacement struct {
	X           int  `json:"x"`
	Y           int  `json:"y"`
	Width       int  `json:"width"`
	Height      int  `json:"height"`
	Maximized   bool `json:"maximized,omitempty"`
	FullScreen  bool `json:"fullScreen,omitempty"`
	PixelX      int  `json:"pixelX,omitzero"`
	PixelY      int  `json:"pixelY,omitzero"`
	PixelWidth  int  `json:"pixelWidth,omitzero"`
	PixelHeight int  `json:"pixelHeight,omitzero"`
}
