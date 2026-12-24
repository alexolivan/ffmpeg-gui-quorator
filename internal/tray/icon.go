// Package tray wraps fyne.io/systray for optional desktop system tray integration.
package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"runtime"
	"sync"
)

var (
	iconOnce sync.Once
	pngBytes []byte
	icoBytes []byte
)

// IconBytes returns the embedded PNG (Linux/macOS) or ICO-wrapped PNG (Windows) tray icon.
func IconBytes() []byte {
	iconOnce.Do(func() {
		pngBytes = buildPNG(32)
		icoBytes = wrapICO(pngBytes, 32, 32)
	})
	if runtime.GOOS == "windows" {
		return icoBytes
	}
	return pngBytes
}

// IconForOS prepares a caller-provided PNG icon for the current OS tray backend.
// On Windows, fyne.io/systray expects ICO bytes, so valid PNGs up to 256x256 are wrapped in an ICO container.
func IconForOS(iconPNG []byte) []byte {
	if len(iconPNG) == 0 {
		return IconBytes()
	}
	if runtime.GOOS == "windows" {
		if ico := EncodeICOFromPNG(iconPNG); len(ico) > 0 {
			return ico
		}
		return IconBytes()
	}
	return iconPNG
}

// EncodeICOFromPNG wraps a PNG image (1x1 to 256x256) in a single-entry ICO container.
func EncodeICOFromPNG(pngData []byte) []byte {
	if len(pngData) == 0 {
		return nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngData))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 256 || cfg.Height > 256 {
		return nil
	}
	// Per the ICO spec, a dimension of 256 pixels is stored as 0.
	return wrapICO(pngData, uint8(cfg.Width%256), uint8(cfg.Height%256))
}

func buildPNG(size int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	c := float64(size) / 2.0
	rOuter := float64(size) * 0.39
	rInner := float64(size) * 0.17

	bg := color.NRGBA{R: 15, G: 17, B: 23, A: 255}
	lime := color.NRGBA{R: 212, G: 255, B: 91, A: 255}
	blue := color.NRGBA{R: 59, G: 130, B: 246, A: 255}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - c + 0.5
			dy := float64(y) - c + 0.5
			dist := math.Hypot(dx, dy)
			switch {
			case dist <= rInner:
				img.SetNRGBA(x, y, lime)
			case dist >= rOuter-2.2 && dist <= rOuter:
				img.SetNRGBA(x, y, blue)
			case dist <= float64(size)*0.47:
				img.SetNRGBA(x, y, bg)
			default:
				img.SetNRGBA(x, y, color.NRGBA{A: 0})
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func wrapICO(pngData []byte, width, height uint8) []byte {
	var buf bytes.Buffer
	// ICONDIR: reserved(0), type(1=icon), count(1)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	// ICONDIRENTRY
	buf.WriteByte(width)
	buf.WriteByte(height)
	buf.WriteByte(0)
	buf.WriteByte(0)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngData)))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(22))
	buf.Write(pngData)
	return buf.Bytes()
}
