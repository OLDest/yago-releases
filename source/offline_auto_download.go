package main

import (
	"os"
	"path/filepath"

	"yago/internal/audio"
	"yago/internal/music"
	"yago/internal/offline"
)

// loadAutoDownload enables autosave only after the user has opted in.
func loadAutoDownload() bool {
	data, err := os.ReadFile(filepath.Join(stateDir, "auto-download"))
	return err == nil && string(data) == "1"
}

// toggleAutoDownload persists the setting off the UI thread before applying it.
func (u *UI) toggleAutoDownload() {
	if u.off.savingAutoDownload {
		return
	}
	u.off.savingAutoDownload = true
	value := "1"
	if u.off.autoDownload {
		value = "0"
	}
	path := filepath.Join(stateDir, "auto-download")
	go func() {
		err := os.WriteFile(path, []byte(value), 0600)
		u.emit(event{kind: "offline-download-setting", message: value, err: err})
	}()
}

// applyAutoDownloadSetting updates the open settings and cancels automatic work when disabled.
func (u *UI) applyAutoDownloadSetting(e event) {
	u.off.savingAutoDownload = false
	if e.err != nil {
		u.status = "Не удалось сохранить настройку автоскачивания"
		return
	}
	u.off.autoDownload = e.message == "1"
	if u.off.autoDownload {
		u.status = "Автоскачивание включено"
	} else {
		u.status = "Автоскачивание выключено"
		u.off.autoDownloadPlayID = 0
		if u.off.manager != nil {
			u.off.manager.CancelAutomatic()
		}
	}
	if u.disc.menu == "offline-settings" {
		u.offlineSettingsMenu()
	}
}

// queueAutoDownload saves an online track to the manual download destination after playback advances half a second.
func (u *UI) queueAutoDownload(s audio.Snapshot) {
	if !u.off.autoDownload || u.off.savingAutoDownload || u.off.manager == nil ||
		u.queueOffline || demo || s.ID == 0 || s.ID != u.playID || !s.Playing ||
		u.off.autoDownloadPlayID == s.ID ||
		u.current.ID == "" || music.IsLocal(u.current.ID) || s.Position < u.requestedOffset+0.5 {
		return
	}
	job := u.offlineJob(u.current, u.off.target)
	if job.Resolve == nil {
		return
	}
	u.off.autoDownloadPlayID = s.ID
	job.Automatic = true
	_, _ = u.off.manager.Enqueue([]offline.Job{job})
}
