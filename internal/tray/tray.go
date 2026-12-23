package tray

import "sync"

// Callbacks connects system tray menu clicks to the desktop window and application lifecycle.
type Callbacks struct {
	OnShowHide func()
	OnQuit     func()
	IconPNG    []byte
}

type platformBackend interface {
	UpdateStatus(label string)
	Quit()
}

// Manager wraps the platform-specific system tray backend with safe fallback when unavailable.
type Manager struct {
	mu       sync.Mutex
	ready    bool
	backend  platformBackend
	quitOnce sync.Once
}

// NewManager initializes a Manager and starts the platform tray backend without blocking.
// If no system tray is available in the current session, it returns an inactive Manager.
func NewManager(cb Callbacks) *Manager {
	m := &Manager{}
	iconPNG := cb.IconPNG
	if len(iconPNG) == 0 {
		iconPNG = IconBytes()
	}

	func() {
		defer func() {
			_ = recover()
		}()
		backend, err := startPlatformTray(cb, iconPNG)
		if err != nil || backend == nil {
			return
		}
		m.mu.Lock()
		m.backend = backend
		m.ready = true
		m.mu.Unlock()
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
	backend := m.backend
	ready := m.ready
	m.mu.Unlock()
	if !ready || backend == nil {
		return
	}
	backend.UpdateStatus(label)
}

// Quit tears down the tray icon cleanly.
func (m *Manager) Quit() {
	if m == nil {
		return
	}
	m.quitOnce.Do(func() {
		m.mu.Lock()
		backend := m.backend
		m.ready = false
		m.backend = nil
		m.mu.Unlock()

		if backend == nil {
			return
		}
		defer func() {
			_ = recover()
		}()
		backend.Quit()
	})
}
