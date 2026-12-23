//go:build linux || freebsd || openbsd || netbsd

package tray

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDecodeARGBPixmap(t *testing.T) {
	pngData := IconBytes()
	pm, ok := decodeARGBPixmap(pngData)
	if !ok {
		t.Fatal("expected decodeARGBPixmap to succeed on IconBytes()")
	}
	if pm.W != 32 || pm.H != 32 {
		t.Fatalf("expected 32x32 pixmap, got %dx%d", pm.W, pm.H)
	}
	if len(pm.Pix) != int(pm.W*pm.H*4) {
		t.Fatalf("expected %d ARGB bytes, got %d", pm.W*pm.H*4, len(pm.Pix))
	}
	if _, ok := decodeARGBPixmap([]byte("not-a-png")); ok {
		t.Fatal("expected decodeARGBPixmap to fail on invalid data")
	}
}

func TestWriteTrayIconFiles(t *testing.T) {
	cacheDir := t.TempDir()
	dataDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)
	t.Setenv("XDG_DATA_HOME", dataDir)

	pngData := IconBytes()
	iconName, themePath := writeTrayIconFiles(pngData)
	if iconName != trayIconName {
		t.Fatalf("expected iconName %q, got %q", trayIconName, iconName)
	}
	expectedThemePath := filepath.Join(cacheDir, trayIconName, "icons")
	if themePath != expectedThemePath {
		t.Fatalf("expected themePath %q, got %q", expectedThemePath, themePath)
	}

	paths := []string{
		filepath.Join(themePath, trayIconName+".png"),
		filepath.Join(themePath, "hicolor", "48x48", "apps", trayIconName+".png"),
		filepath.Join(dataDir, "icons", "hicolor", "48x48", "apps", trayIconName+".png"),
	}
	for _, p := range paths {
		got, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("expected icon file %s: %v", p, err)
		}
		if !bytes.Equal(got, pngData) {
			t.Fatalf("icon file %s content mismatch", p)
		}
	}
}

func TestBuildMenuLayout(t *testing.T) {
	status := "Listening https://0.0.0.0:9443 (1 leases)"
	root := buildMenuLayout(status)
	if root.ID != 0 {
		t.Fatalf("expected root ID 0, got %d", root.ID)
	}
	if len(root.Children) != 4 {
		t.Fatalf("expected 4 menu items, got %d", len(root.Children))
	}

	gotIDs := make([]int32, 0, len(root.Children))
	for _, childVar := range root.Children {
		child, ok := childVar.Value().(dbusMenuLayout)
		if !ok {
			t.Fatalf("expected dbusMenuLayout child, got %T", childVar.Value())
		}
		gotIDs = append(gotIDs, child.ID)
		if child.ID == 1 {
			if got := child.Props["label"].Value().(string); got != status {
				t.Fatalf("expected status label %q, got %q", status, got)
			}
			if enabled := child.Props["enabled"].Value().(bool); enabled {
				t.Fatal("expected status item to be disabled")
			}
		}
	}
	for i, want := range []int32{1, 2, 3, 4} {
		if gotIDs[i] != want {
			t.Fatalf("child[%d]: expected ID %d, got %d", i, want, gotIDs[i])
		}
	}
}
