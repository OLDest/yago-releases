package main

import (
	"gioui.org/app"
	gioevent "gioui.org/io/event"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"yago/internal/mobile"
	"yago/internal/winkeys"
)

type platformSettings struct {
	volume atomic.Bool
	keys   winkeys.Status
}

func (u *UI) volumeKeyMenu(items []menuEntry) []menuEntry {
	label := "Клавиши громкости — Windows"
	if u.platform.volume.Load() {
		label = "Клавиши громкости — YaGo"
	}
	return append(items, menuEntry{Label: label, Action: "volume-keys"})
}

func (u *UI) toggleVolumeKeys() {
	on := !u.platform.volume.Load()
	value := "0"
	if on {
		value = "1"
	}
	if err := os.WriteFile(filepath.Join(stateDir, "volume-keys"), []byte(value), 0600); err != nil {
		u.status = "Не удалось сохранить настройку клавиш громкости"
		return
	}
	u.platform.volume.Store(on)
	u.profileMenu()
	if !u.platform.keys.RefreshVolume() {
		u.status = "Настройка применится после перезапуска YaGo"
	}
}

func (u *UI) initPlatform() {
	value, err := os.ReadFile(filepath.Join(stateDir, "volume-keys"))
	u.platform.volume.Store(err != nil || string(value) != "0")
	emit := func(command string) {
		select {
		case mobile.Commands <- command:
		case <-u.ctx.Done():
		}
	}
	report := func(names []string) {
		log.Print("Hotkeys unavailable: " + strings.Join(names, ", "))
		u.emit(event{kind: "message", message: "Горячие клавиши заняты: " + strings.Join(names, ", ")})
	}
	u.platform.keys = <-winkeys.Start(u.ctx, &u.platform.volume, emit, report)
	if missing := u.platform.keys.Unavailable; len(missing) > 0 {
		go report(missing)
	}
}
func (u *UI) platformEvent(e gioevent.Event) {
	if v, ok := e.(app.Win32ViewEvent); ok && v.HWND != 0 {
		go u.w.Run(func() {
			if !winkeys.Attach(v.HWND, &u.platform.volume, func(command string) {
				select {
				case mobile.Commands <- command:
				default:
				}
			}) {
				log.Print("Windows app commands unavailable")
			}
		})
	}
}
