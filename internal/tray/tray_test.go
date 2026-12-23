package tray

import (
	"bytes"
	"image/png"
	"runtime"
	"testing"
)

func TestIconBytesValidFormat(t *testing.T) {
	data := IconBytes()
	if len(data) == 0 {
		t.Fatal("expected non-empty icon bytes")
	}
	if runtime.GOOS != "windows" {
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("expected valid PNG icon bytes on %s: %v", runtime.GOOS, err)
		}
		if img.Bounds().Dx() == 0 || img.Bounds().Dy() == 0 {
			t.Fatalf("expected non-zero PNG dimensions, got %v", img.Bounds())
		}
	}
}

func TestNilManagerSafe(t *testing.T) {
	var m *Manager
	if m.IsReady() {
		t.Fatal("expected nil Manager.IsReady() to return false")
	}
	m.UpdateStatus("test")
	m.Quit()
}
