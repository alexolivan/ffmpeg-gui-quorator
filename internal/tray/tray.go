package tray

import (
	"sync"
	"time"

	"fyne.io/systray"
)

// Callbacks connects system tray menu clicks to the desktop window and application lifecycle.
type Callbacks struct {
	OnShowHide func()
	OnQuit     func()
}

// Manager safely wraps fyne.io/systray with fallback when no desktop tray is present.
type Manager struct {
	mu         sync.Mutex
	ready      bool
	statusItem *systray.MenuItem
	callbacks  Callbacks
	endFn      func()
	quitOnce   sync.Once
}

// NewManager initializes a Manager and starts the tray loop without blocking the caller loop.
// If no system tray watcher is available on the session bus, it returns an inactive Manager.
func NewManager(cb Callbacks) *Manager {
	m := &Manager{callbacks: cb}
	if !trayAvailable() {
		return m
	}

	func() {
		defer func() {
			_ = recover()
		}()
		readyCh := make(chan struct{})
		var readyOnce sync.Once
		start, end := systray.RunWithExternalLoop(func() {
			m.mu.Lock()
			m.ready = true
			systray.SetIcon(IconBytes())
			systray.SetTitle("Quorator")
			systray.SetTooltip("ffmpeg-gui-quorator")

			m.statusItem = systray.AddMenuItem("Witness: Initializing", "")
			m.statusItem.Disable()
			systray.AddSeparator()
			showItem := systray.AddMenuItem("Show / Hide Window", "Toggle Quorator window")
			quitItem := systray.AddMenuItem("Quit", "Exit ffmpeg-gui-quorator")
			m.mu.Unlock()
			readyOnce.Do(func() { close(readyCh) })

			go func() {
				for {
					select {
					case <-showItem.ClickedCh:
						if m.callbacks.OnShowHide != nil {
							m.callbacks.OnShowHide()
						}
					case <-quitItem.ClickedCh:
						if m.callbacks.OnQuit != nil {
							m.callbacks.OnQuit()
						}
						return
					}
				}
			}()
		}, func() {
			m.mu.Lock()
			m.ready = false
			m.mu.Unlock()
		})
		m.mu.Lock()
		m.endFn = end
		m.mu.Unlock()
		start()
		select {
		case <-readyCh:
		case <-time.After(250 * time.Millisecond):
		}
	}()
	return m
}

// IsReady reports whether the OS system tray initialized cleanly.
func (m *Manager) IsReady() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ready
}

// UpdateStatus refreshes the tray status label and tooltip.
func (m *Manager) UpdateStatus(label string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	item := m.statusItem
	ready := m.ready
	m.mu.Unlock()
	if !ready || item == nil {
		return
	}
	item.SetTitle(label)
	systray.SetTooltip("ffmpeg-gui-quorator — " + label)
}

// Quit tears down the tray icon cleanly.
func (m *Manager) Quit() {
	if m == nil {
		return
	}
	m.quitOnce.Do(func() {
		m.mu.Lock()
		endFn := m.endFn
		ready := m.ready
		m.ready = false
		m.mu.Unlock()

		defer func() {
			_ = recover()
		}()
		if endFn != nil {
			endFn()
		} else if ready {
			systray.Quit()
		}
	})
}
