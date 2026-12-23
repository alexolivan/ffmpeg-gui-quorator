//go:build windows || darwin

package tray

import (
	"sync"
	"time"

	"fyne.io/systray"
)

type systrayBackend struct {
	mu         sync.Mutex
	ready      bool
	statusItem *systray.MenuItem
	endFn      func()
}

func startPlatformTray(cb Callbacks, iconPNG []byte) (platformBackend, error) {
	b := &systrayBackend{}
	readyCh := make(chan struct{})
	var readyOnce sync.Once

	start, end := systray.RunWithExternalLoop(func() {
		b.mu.Lock()
		b.ready = true
		iconData := IconBytes()
		if len(iconPNG) > 0 {
			iconData = iconPNG
		}
		systray.SetIcon(iconData)
		systray.SetTitle("Quorator")
		systray.SetTooltip("ffmpeg-gui-quorator")

		b.statusItem = systray.AddMenuItem("Witness: Initializing", "")
		b.statusItem.Disable()
		systray.AddSeparator()
		showItem := systray.AddMenuItem("Show / Hide Window", "Toggle Quorator window")
		quitItem := systray.AddMenuItem("Quit", "Exit ffmpeg-gui-quorator")
		b.mu.Unlock()
		readyOnce.Do(func() { close(readyCh) })

		go func() {
			for {
				select {
				case <-showItem.ClickedCh:
					if cb.OnShowHide != nil {
						cb.OnShowHide()
					}
				case <-quitItem.ClickedCh:
					if cb.OnQuit != nil {
						cb.OnQuit()
					}
					return
				}
			}
		}()
	}, func() {
		b.mu.Lock()
		b.ready = false
		b.mu.Unlock()
	})

	b.mu.Lock()
	b.endFn = end
	b.mu.Unlock()
	start()

	select {
	case <-readyCh:
	case <-time.After(250 * time.Millisecond):
	}
	return b, nil
}

func (b *systrayBackend) UpdateStatus(label string) {
	b.mu.Lock()
	item := b.statusItem
	ready := b.ready
	b.mu.Unlock()
	if !ready || item == nil {
		return
	}
	item.SetTitle(label)
	systray.SetTooltip("ffmpeg-gui-quorator — " + label)
}

func (b *systrayBackend) Quit() {
	b.mu.Lock()
	endFn := b.endFn
	ready := b.ready
	b.ready = false
	b.mu.Unlock()

	if endFn != nil {
		endFn()
	} else if ready {
		systray.Quit()
	}
}
