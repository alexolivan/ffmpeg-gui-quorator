package tray

import (
	"sync"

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
}

// NewManager initializes a Manager and registers the tray menu without blocking the caller loop.
func NewManager(cb Callbacks) *Manager {
	m := &Manager{callbacks: cb}
	func() {
		defer func() {
			_ = recover()
		}()
		systray.Register(func() {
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
	m.mu.Lock()
	ready := m.ready
	m.mu.Unlock()
	if ready {
		systray.Quit()
	}
}
