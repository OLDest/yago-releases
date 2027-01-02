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
const deviceMusicTitle = "Память устройства"

// withDeviceSource makes the explicitly granted device folder available from existing source/library menus.
func (u *UI) withDeviceSource(entries []menuEntry) []menuEntry {
	if runtime.GOOS == "android" || runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		entries = append(entries, menuEntry{Label: deviceMusicTitle, Action: "device-music"})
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
		u.openDesktopMusic(choose)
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
	ctx, cancel, gen := u.begin(deviceMusicTitle)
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
		if ctx.Err() == nil {
			u.emit(event{kind: "device-music", gen: gen, tracks: result.Tracks, message: deviceSummary(len(result.Tracks), result.Limited, result.Skipped), err: err})
		}
	}()
}

func deviceSummary(count int, limited bool, skipped int) string {
	message := fmt.Sprintf("%s · треков: %d", deviceMusicTitle, count)
	if limited {
		message += " · достигнут лимит сканирования"
	}
	if skipped > 0 {
		message += fmt.Sprintf(" · пропущено файлов: %d", skipped)
	}
	return message
}
