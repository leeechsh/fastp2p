//go:build !nsgotui && (darwin || windows)

package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"runtime"
)

//go:embed assets/fastpeer.ico
var appICO []byte

// icon is the tray icon. Windows shows the app icon as it is; the macOS menu
// bar draws a template image in its own colors, so it gets the same figure
// as a monochrome silhouette.
func icon() []byte {
	if runtime.GOOS == "windows" {
		if b := icoPNG(appICO, 32); b != nil {
			return b
		}
	}
	return trayGlyph()
}

// icoPNG returns the PNG image of the given size in an ICO file whose
// images are stored as PNG, as make-icons.py writes them.
func icoPNG(ico []byte, size int) []byte {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return nil
	}
	for i, n := 0, int(binary.LittleEndian.Uint16(ico[4:])); i < n; i++ {
		e := 6 + 16*i
		if e+16 > len(ico) {
			return nil
		}
		w := int(ico[e])
		if w == 0 {
			w = 256
		}
		length, offset := int(binary.LittleEndian.Uint32(ico[e+8:])), int(binary.LittleEndian.Uint32(ico[e+12:]))
		if w != size || offset < 0 || length <= 0 || offset+length > len(ico) {
			continue
		}
		if b := ico[offset : offset+length]; bytes.HasPrefix(b, []byte("\x89PNG")) {
			return b
		}
	}
	return nil
}

// The silhouette follows assets/icon.svg in its 1024-unit coordinates: two
// peers joined by a bar, and the gateway above them, fainter, with dotted
// lines down to each peer. Like the menu bar's own icons it is an 18-point
// square at 2x with the figure about 15 points wide and lighter strokes
// than the app icon.
const (
	glyphW, glyphH = 36, 36 // pixels
	glyphScale     = 19.0   // icon units per pixel
	glyphX         = 512 - glyphW/2*glyphScale
	glyphY         = 487 - glyphH/2*glyphScale
)

// coverage is how much of the figure covers the point, from 0 to 1.
func coverage(x, y float64) float64 {
	in := func(cx, cy, r float64) bool { return (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r }
	// Holes in the peers stay clear, even where the bar crosses them.
	if in(330, 580, 58) || in(694, 580, 58) {
		return 0
	}
	if in(330, 580, 104) || in(694, 580, 104) || (x >= 330 && x <= 694 && math.Abs(y-580) <= 22) {
		return 1
	}
	if in(512, 330, 44) {
		return 0.6
	}
	for _, t := range []float64{0.2, 0.8} {
		if in(466-56*t, 392+76*t, 20) || in(558+56*t, 392+76*t, 20) {
			return 0.6
		}
	}
	return 0
}

func trayGlyph() []byte {
	im := image.NewNRGBA(image.Rect(0, 0, glyphW, glyphH))
	const samples = 4
	for py := 0; py < glyphH; py++ {
		for px := 0; px < glyphW; px++ {
			var sum float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					x := glyphX + (float64(px)+(float64(sx)+0.5)/samples)*glyphScale
					y := glyphY + (float64(py)+(float64(sy)+0.5)/samples)*glyphScale
					sum += coverage(x, y)
				}
			}
			if a := sum / (samples * samples); a > 0 {
				im.SetNRGBA(px, py, color.NRGBA{0, 0, 0, uint8(math.Round(a * 255))})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, im)
	return buf.Bytes()
}
