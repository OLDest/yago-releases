package main

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"yago/internal/mobile"
	"yago/internal/music"
)

const deviceMusicPlaylist = "device-music"

// withDeviceSource makes the explicitly granted device folder available from existing source/library menus.
func (u *UI) withDeviceSource(entries []menuEntry) []menuEntry {
	if runtime.GOOS == "android" {
		entries = append(entries, menuEntry{Label: "Память устройства", Action: "device-music"})
	}
	return entries
}

// isDeviceMusicView distinguishes external files from the app-owned downloaded library.
func (u *UI) isDeviceMusicView() bool {
	return u.page == "offline-tracks" && u.off.view == deviceMusicPlaylist
}

// openDeviceMusic selects a folder or scans its existing read grant on a cancellable worker.
func (u *UI) openDeviceMusic(choose bool) {
	if runtime.GOOS != "android" {
		return
	}
	u.rememberNavigation()
	u.closeMenu()
	value, err := mobile.Call("localMusicHasFolder", "")
	if err != nil {
		u.status = "Не удалось открыть источник устройства"
		return
	}
	if choose || value != "true" {
		if _, err = mobile.Call("localMusicChoose", ""); err != nil {
			u.status = "Не удалось открыть выбор папки"
		} else {
			u.status = "Выберите папку с MP3 или FLAC"
		}
		return
	}
	ctx, cancel, gen := u.begin("Память устройства")
	u.shell.tab = "library"
	go func() {
		defer cancel()
		id := strconv.FormatUint(gen, 10)
		stop := context.AfterFunc(ctx, func() { _, _ = mobile.Call("localMusicCancel", id) })
		defer stop()
		raw, err := mobile.Call("localMusicScan", id)
		var result struct {
			Tracks  []music.Track `json:"tracks"`
			Limited bool          `json:"limited"`
			Skipped int           `json:"skipped"`
		}
		if err == nil {
			err = json.Unmarshal([]byte(raw), &result)
		}
		if err == nil {
			if len(result.Tracks) > 2000 {
				err = fmt.Errorf("слишком много локальных треков")
			}
			for _, t := range result.Tracks {
				if !music.IsLocal(t.ID) || !strings.HasPrefix(t.LocalURI, "content://") {
					err = fmt.Errorf("неверный локальный трек")
					break
				}
			}
		}
		message := fmt.Sprintf("Память устройства · %d треков", len(result.Tracks))
		if result.Limited {
			message += " · показаны первые 2000 треков"
		}
		if result.Skipped > 0 {
			message += fmt.Sprintf(" · пропущено файлов: %d", result.Skipped)
		}
		if ctx.Err() == nil {
			u.emit(event{kind: "device-music", gen: gen, tracks: result.Tracks, message: message, err: err})
		}
	}()
}
