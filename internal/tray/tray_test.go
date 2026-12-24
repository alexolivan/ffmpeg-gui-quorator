package tray

import (
	"bytes"
	"encoding/binary"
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

func TestEncodeICOFromPNG256(t *testing.T) {
	cases := []struct {
		name string
		size int
		want byte
	}{
		{name: "32px", size: 32, want: 32},
		{name: "256px", size: 256, want: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pngData := buildPNG(tc.size)
			ico := EncodeICOFromPNG(pngData)
			if len(ico) != 22+len(pngData) {
				t.Fatalf("unexpected ICO length: got %d, want %d", len(ico), 22+len(pngData))
			}
			wantHeader := []byte{0x00, 0x00, 0x01, 0x00, 0x01, 0x00}
			if !bytes.Equal(ico[:6], wantHeader) {
				t.Fatalf("unexpected ICO header: %x", ico[:6])
			}
			if ico[6] != tc.want || ico[7] != tc.want {
				t.Fatalf("unexpected ICO dimensions: got %dx%d, want %dx%d", ico[6], ico[7], tc.want, tc.want)
			}
			payloadLen := binary.LittleEndian.Uint32(ico[14:18])
			if int(payloadLen) != len(pngData) {
				t.Fatalf("unexpected ICO payload length: got %d, want %d", payloadLen, len(pngData))
			}
			dataOffset := binary.LittleEndian.Uint32(ico[18:22])
			if dataOffset != 22 {
				t.Fatalf("unexpected ICO data offset: got %d, want 22", dataOffset)
			}
			if !bytes.Equal(ico[22:26], []byte{0x89, 'P', 'N', 'G'}) {
				t.Fatalf("expected embedded PNG signature, got %x", ico[22:26])
			}
		})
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
