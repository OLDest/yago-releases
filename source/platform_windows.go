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

// toggleVolumeKeys saves the Windows-wide YaGo preference before changing hotkeys.
func (u *UI) toggleVolumeKeys() {
	on := !u.platform.volume.Load()
	value := "0"
	if on {
		value = "1"
	}
	if err := saveVolumeKeys(value); err != nil {
		u.status = "Не удалось сохранить настройку клавиш громкости"
		return
	}
	u.platform.volume.Store(on)
	u.profileMenu()
	if !u.platform.keys.RefreshVolume() {
		u.status = "Настройка применится после перезапуска YaGo"
	}
}

// initPlatform restores the volume-key preference before registering hotkeys.
func (u *UI) initPlatform() {
	u.platform.volume.Store(loadVolumeKeys(stateDir))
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

// volumeKeysPath locates the preference shared by all YaGo copies for this user.
func volumeKeysPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "YaGo", "volume-keys"), nil
}

// saveVolumeKeys stores the preference independently of the executable directory.
func saveVolumeKeys(value string) error {
	path, err := volumeKeysPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(value), 0600)
}

// loadVolumeKeys imports an existing portable preference on first use.
func loadVolumeKeys(state string) bool {
	path, err := volumeKeysPath()
	if err == nil {
		value, readErr := os.ReadFile(path)
		if readErr == nil {
			return strings.TrimSpace(string(value)) != "0"
		}
		if !os.IsNotExist(readErr) {
			log.Printf("Read volume-key preference: %v", readErr)
		}
	}
	value, err := os.ReadFile(filepath.Join(state, "volume-keys"))
	mode := strings.TrimSpace(string(value))
	if err == nil && (mode == "0" || mode == "1") {
		if err := saveVolumeKeys(mode); err != nil {
			log.Printf("Migrate volume-key preference: %v", err)
		}
		return mode == "1"
	}
	return true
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
