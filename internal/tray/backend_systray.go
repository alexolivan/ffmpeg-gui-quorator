//go:build windows || darwin

package tray

import (
	"runtime"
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

	onReady := func() {
		b.mu.Lock()
		b.ready = true
		iconData := IconForOS(iconPNG)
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
	}

	onExit := func() {
		b.mu.Lock()
		b.ready = false
		b.mu.Unlock()
	}

	if runtime.GOOS == "windows" {
		// On Windows, fyne.io/systray's RunWithExternalLoop registers the HWND on the caller's
		// goroutine and runs GetMessage on a separate goroutine, breaking Win32 thread affinity.
		// systray.Run keeps CreateWindowEx and the message loop on one locked OS thread.
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			systray.Run(onReady, onExit)
		}()
	} else {
		start, end := systray.RunWithExternalLoop(onReady, onExit)
		b.mu.Lock()
		b.endFn = end
		b.mu.Unlock()
		start()
	}

	select {
	case <-readyCh:
	case <-time.After(2 * time.Second):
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
