//go:build !(linux || freebsd || openbsd || netbsd)

package tray

func trayAvailable() bool {
	return true
}
