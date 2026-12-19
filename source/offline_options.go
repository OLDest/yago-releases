package main

import (
	"runtime"
	"strconv"
	"strings"
	"yago/internal/music"
	"yago/internal/offline"
)

// listActions exposes playlist deletion only for an explicitly opened downloaded collection.
func (u *UI) listActions() []menuEntry {
	if u.isDeviceMusicView() {
		return []menuEntry{{Label: "Обновить папку", Action: "device-music"}, {Label: "Выбрать другую папку…", Action: "device-music-change"}}
	}
	entries := []menuEntry{{Label: "Скачать все треки", Action: "save-list"}}
	if u.page == "offline-tracks" && u.off.view != automaticOfflinePlaylist {
		label := "Удалить плейлист…"
		if u.off.view == offline.DefaultID {
			label = "Очистить плейлист…"
		}
		entries = append(entries, menuEntry{Label: label, Action: "offline-delete", ID: music.ID(u.off.view)})
	}
	return entries
}

// offlineSettingsMenu shows the storage limit and independent automation settings.
func (u *UI) offlineSettingsMenu() {
	if u.off.library == nil {
		u.status = "Оффлайн-хранилище недоступно"
		return
	}
	limit := u.off.library.Limit()
	label := "Без ограничения"
	if limit > 0 {
		label = sizeLabel(limit)
	}
	entries := []menuEntry{
		{Label: "Лимит места: " + label, Action: "offline-budget"},
		{Label: "Автоскачивание прослушиваемых треков", Action: "offline-download-toggle", Selected: u.off.autoDownload},
	}
	if runtime.GOOS == "android" {
		entries = append(entries, menuEntry{Label: "Автоматически офлайн / онлайн", Action: "offline-auto-toggle", Selected: u.offlineAuto.enabled})
	}
	u.showMenu("offline-settings", entries)
}

// offlineOptionAction routes destructive actions through confirmation and performs disk maintenance off the UI lock.
func (u *UI) offlineOptionAction(x menuEntry) bool {
	switch x.Action {
	case "offline-download-toggle":
		u.toggleAutoDownload()
	case "offline-auto-toggle":
		u.toggleOfflineAutomation()
	case "device-music":
		u.openDeviceMusic(false)
	case "device-music-change":
		u.openDeviceMusic(true)
	case "offline-settings":
		u.offlineSettingsMenu()
	case "offline-budget":
		u.openOfflineBudget()
	case "offline-delete":
		if u.off.deleting {
			u.status = "Дождитесь удаления плейлиста"
			return true
		}
		label := "Удалить плейлист «" + u.offlineName(string(x.ID)) + "»?"
		if string(x.ID) == offline.DefaultID {
			label = "Очистить плейлист «Оффлайн»?"
		}
		u.showMenu("offline-delete-confirm", []menuEntry{{Label: label, Action: "offline-delete-confirm", ID: x.ID}, {Label: "Отмена", Action: "offline-cancel"}})
	case "offline-delete-confirm":
		if u.off.manager == nil || u.off.deleting {
			return true
		}
		id := string(x.ID)
		u.closeMenu()
		u.off.deleting = true
		if u.queueOffline && u.offlineQueuePlaylist == id {
			u.player.Stop()
			u.queue = nil
			u.current = music.Track{}
			u.index = -1
			u.stopped = true
			u.serviceActive = false
			u.clearPlayback()
		}
		manager, ctx, library := u.off.manager, u.ctx, u.off.library
		go func() {
			err := manager.DeletePlaylist(ctx, id)
			u.emit(event{kind: "offline-maintained", err: err, savedIDs: library.IDs(), message: "Плейлист удалён; общие треки сохранены"})
		}()
	case "offline-cancel":
		u.closeMenu()
	default:
		if !strings.HasPrefix(x.Action, "offline-limit:") {
			return false
		}
		limit, err := strconv.ParseInt(strings.TrimPrefix(x.Action, "offline-limit:"), 10, 64)
		if err != nil || limit < 0 || u.off.library == nil {
			return true
		}
		u.closeMenu()
		library := u.off.library
		u.protectOffline()
		go func() {
			err := library.SetLimit(limit)
			u.emit(event{kind: "offline-budgeted", err: err, savedIDs: library.IDs(), message: "Лимит места сохранён"})
		}()
	}
	return true
}

// protectOffline excludes current, fading and next songs from automatic deletion.
func (u *UI) protectOffline() {
	if u.off.library == nil {
		return
	}
	next := music.ID("")
	if i := u.nextIndex(); i >= 0 && i < len(u.queue) {
		next = u.queue[i].ID
	}
	u.off.library.Protect(u.current.ID, u.off.previous, next)
}

// touchOffline records real playback and queues eligible tracks when autosave is enabled.
func (u *UI) touchOffline() {
	if u.off.library == nil || u.player == nil {
		return
	}
	s := u.player.Snapshot()
	if s.ID != u.playID || !s.Playing {
		return
	}
	u.queueAutoDownload(s)
	if u.off.lastTouch == u.playID {
		return
	}
	u.off.lastTouch = u.playID
	library, id := u.off.library, u.current.ID
	go func() {
		if err := library.Touch(id); err != nil {
			u.emit(event{kind: "message", message: "Не удалось сохранить время прослушивания"})
		}
	}()
}

// reconcileOfflineQueue removes evicted/deleted memberships while preserving the remaining shuffle order and pause state.
func (u *UI) reconcileOfflineQueue(ids []music.ID) {
	if !u.queueOffline || music.IsLocal(u.current.ID) || len(u.queue) == 0 {
		return
	}
	valid := make(map[music.ID]bool, len(ids))
	for _, id := range ids {
		valid[id] = true
	}
	mapping := map[int]int{}
	queue := make([]music.Track, 0, len(u.queue))
	for i, t := range u.queue {
		if valid[t.ID] {
			mapping[i] = len(queue)
			queue = append(queue, t)
		}
	}
	if len(queue) == len(u.queue) {
		return
	}
	order := make([]int, 0, len(queue))
	for _, old := range u.order {
		if i, ok := mapping[old]; ok {
			order = append(order, i)
		}
	}
	oldIndex := u.index
	u.queue = queue
	u.order = order
	if len(queue) == 0 {
		u.player.Stop()
		u.current = music.Track{}
		u.index = -1
		u.stopped = true
		u.serviceActive = false
		u.discardOfflineResume()
		u.clearPlayback()
		return
	}
	if index, ok := mapping[oldIndex]; ok {
		u.index = index
		for p, i := range order {
			if i == index {
				u.orderPos = p
				break
			}
		}
		u.savePlayback(true)
		return
	}
	paused := u.pauseRequested || u.stopped || !u.player.Snapshot().Playing
	index := 0
	if len(order) > 0 {
		index = order[min(u.orderPos, len(order)-1)]
	}
	u.startAt(index, 0, paused, false)
}
