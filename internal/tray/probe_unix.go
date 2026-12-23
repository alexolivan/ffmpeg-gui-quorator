//go:build linux || freebsd || openbsd || netbsd

package tray

import "github.com/godbus/dbus/v5"

// trayAvailable checks whether a StatusNotifierWatcher is currently owned on the session bus.
// It uses a private bus connection so closing it never affects fyne.io/systray's shared singleton.
func trayAvailable() bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()

	var hasOwner bool
	call := conn.BusObject().Call(
		"org.freedesktop.DBus.NameHasOwner",
		0,
		"org.kde.StatusNotifierWatcher",
	)
	if err := call.Store(&hasOwner); err != nil {
		return false
	}
	return hasOwner
}
