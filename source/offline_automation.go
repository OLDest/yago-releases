package main

import (
	"os"
	"path/filepath"
	"runtime"
	"time"
	"yago/internal/audio"
	"yago/internal/mobile"
	"yago/internal/music"
	"yago/internal/store"
)

const automaticOfflinePlaylist = "automatic-offline"

type offlineAutomation struct {
	enabled, known, online, polling, persisting, saving bool
	checked, retryAt                                    time.Time
	credentialRetry                                     time.Time
	generation                                          uint64
	resume                                              *store.Playback
}

// initOfflineAutomation loads opt-in behavior and only the online queue paired with an automatic offline checkpoint.
func (u *UI) initOfflineAutomation() {
	b, err := os.ReadFile(filepath.Join(stateDir, "auto-offline"))
	u.offlineAuto.enabled = err == nil && string(b) == "1"
	if u.offlineAuto.enabled {
		current, err := store.LoadPlayback(stateDir)
		if err == nil && current.Offline && current.AutoOffline {
			if p, err := store.LoadPlayback(filepath.Join(stateDir, "online-resume")); err == nil && !p.Offline {
				u.offlineAuto.resume = &p
			}
		}
	}
}

// pollConnectivity asks Android for validated connectivity on a bounded, non-network worker.
func (u *UI) pollConnectivity() {
	a := &u.offlineAuto
	if runtime.GOOS != "android" || !a.enabled || a.saving || a.polling || time.Since(a.checked) < 5*time.Second {
		return
	}
	a.polling = true
	sequence := a.generation
	go func() {
		value, err := mobile.Call("networkOnline", "")
		message := "unknown"
		if err == nil {
			if value == "true" {
				message = "online"
			} else if value == "false" {
				message = "offline"
			}
		}
		u.emit(event{kind: "offline-connectivity", featureID: sequence, message: message})
	}()
}

// offlineAutomationEvent applies only current connectivity and persisted setting/queue results.
func (u *UI) offlineAutomationEvent(e event) bool {
	a := &u.offlineAuto
	switch e.kind {
	case "offline-connectivity":
		if e.featureID != a.generation {
			return true
		}
		a.polling = false
		a.checked = time.Now()
		a.known = e.message != "unknown"
		wasOnline := a.online
		a.online = e.message == "online"
		if !wasOnline && a.online && a.resume != nil {
			u.status = "Интернет восстановлен · вернёмся онлайн после текущего трека"
		}
		if p := u.pendingPlayback; a.known && !a.online && !a.persisting && u.current.ID == "" && p != nil &&
			!p.Offline && !p.Demo && (!music.IsMTS(p.Owner) || p.Owner == u.mts.account.UID && u.services.mode == "mts") && p.Playing && !p.Stopped {
			u.prepareOfflineFallback(*p, u.playID)
		}
	case "offline-auto-setting":
		a.saving = false
		if e.err != nil {
			u.status = "Не удалось сохранить настройку офлайн"
			return true
		}
		a.enabled = e.message == "1"
		a.generation++
		a.checked = time.Time{}
		a.polling = false
		if !a.enabled {
			a.resume = nil
		}
		u.offlineSettingsMenu()
	case "offline-fallback-ready":
		a.persisting = false
		if e.featureID != a.generation || e.streamID != u.playID || !a.enabled || a.online || u.queueOffline {
			return true
		}
		if e.err != nil || len(e.tracks) == 0 {
			a.retryAt = time.Now().Add(30 * time.Second)
			u.status = "Для автоматического офлайн нужны загруженные треки"
			return true
		}
		a.resume = e.checkpoint
		u.cancelLibrary()
		u.gen++
		u.busy = false
		u.cancelWaveContinuation()
		u.queueOffline = true
		u.offlineQueuePlaylist = automaticOfflinePlaylist
		u.isWave = false
		u.queue = e.tracks
		u.resetOrder(0)
		u.failedTracks = 0
		index, position := 0, 0.0
		for i, t := range u.queue {
			if t.ID == e.checkpoint.Queue[e.checkpoint.Index].ID {
				index = i
				position = e.checkpoint.Position
				break
			}
		}
		u.page = "offline-tracks"
		u.off.view = automaticOfflinePlaylist
		u.viewWave = false
		u.section = sectionOffline
		u.setTracks(u.queue)
		u.title = "Без интернета · загруженное"
		u.startAt(index, position, false, false)
		u.status = "Нет интернета · воспроизводим загруженное"
	default:
		return false
	}
	return true
}

// toggleOfflineAutomation persists the opt-in setting before changing automatic playback behavior.
func (u *UI) toggleOfflineAutomation() {
	if u.offlineAuto.saving {
		return
	}
	u.offlineAuto.saving = true
	value := "1"
	if u.offlineAuto.enabled {
		value = "0"
	}
	u.closeMenu()
	go func() {
		err := os.WriteFile(filepath.Join(stateDir, "auto-offline"), []byte(value), 0600)
		if err == nil && value == "0" {
			_ = store.DeletePlayback(filepath.Join(stateDir, "online-resume"))
		}
		u.emit(event{kind: "offline-auto-setting", message: value, err: err})
	}()
}

// captureOnlineQueue snapshots provider context and position without changing the current playback checkpoint.
func (u *UI) captureOnlineQueue(s audio.Snapshot) store.Playback {
	position := u.requestedOffset
	if s.ID == u.playID {
		position = s.Position
	}
	p := store.Playback{Version: 1, Owner: u.account.UID, Queue: append([]music.Track(nil), u.queue...), Order: append([]int(nil), u.order...), Index: u.index,
		Position: max(0, min(position, 86400)), Playing: !u.pauseRequested, Volume: u.volume, Muted: u.muted, Shuffled: u.shuffled,
		Wave: u.isWave, Session: u.session, Batch: u.batch}
	if !p.Wave && isMTSList(p.Queue) {
		p.Owner = u.mts.account.UID
	}
	if p.Wave {
		p.WaveContexts = append([]music.WaveContext(nil), u.waveContexts...)
	}
	return p
}

// automaticOfflineTransition switches only at a failed/end boundary and restores online playback between songs.
func (u *UI) automaticOfflineTransition(s audio.Snapshot) bool {
	a := &u.offlineAuto
	if runtime.GOOS != "android" || !a.enabled || a.saving || u.pauseRequested || s.Paused || s.DeviceError || music.IsLocal(u.current.ID) || music.IsMTS(u.current.ID) && !u.queueOffline && u.services.mode != "mts" && !u.waveMixed() {
		return false
	}
	u.pollConnectivity()
	if a.resume != nil && a.known && a.online && u.api == nil && time.Since(a.credentialRetry) > 30*time.Second {
		a.credentialRetry = time.Now()
		u.loadServiceCredentials()
	}
	if a.persisting {
		return true
	}
	if s.Error == "" && !s.Ended {
		return false
	}
	if !u.queueOffline && a.polling && !a.known {
		return true
	}
	if u.queueOffline {
		return u.resumeOnlineAtBoundary()
	}
	if !a.known || a.online || time.Now().Before(a.retryAt) || demo || u.off.library == nil || u.index < 0 || u.index >= len(u.queue) {
		return false
	}
	p := u.captureOnlineQueue(s)
	if p.Validate() != nil {
		return false
	}
	u.prepareOfflineFallback(p, u.playID)
	return true
}

// onlineResumeReady matches the saved queue to the active account on a validated connection.
func (u *UI) onlineResumeReady() bool {
	a := &u.offlineAuto
	return u.queueOffline && a.enabled && !a.saving && a.resume != nil && a.known && a.online &&
		u.api != nil && u.account.UID != "" && (a.resume.Owner == u.account.UID || music.IsMTS(a.resume.Owner) && a.resume.Owner == u.mts.account.UID && !a.resume.Wave)
}

// resumeOnlineAtBoundary restores the saved stream once the downloaded song has finished or failed.
func (u *UI) resumeOnlineAtBoundary() bool {
	if !u.onlineResumeReady() {
		return false
	}
	u.pendingPlayback = u.offlineAuto.resume
	u.offlineAuto.resume = nil
	u.restorePlayback()
	if u.queueOffline {
		return false
	}
	u.status = "Интернет восстановлен · продолжаем онлайн"
	return true
}

// prepareOfflineFallback persists the online checkpoint before changing queues, including startup without internet.
func (u *UI) prepareOfflineFallback(p store.Playback, playID uint64) {
	a := &u.offlineAuto
	if a.persisting || u.off.library == nil || time.Now().Before(a.retryAt) {
		return
	}
	a.persisting = true
	library, sequence := u.off.library, a.generation
	go func() {
		tracks := library.AvailableTracks()
		var err error
		if len(tracks) > 0 {
			err = store.SavePlayback(filepath.Join(stateDir, "online-resume"), p)
		}
		u.emit(event{kind: "offline-fallback-ready", featureID: sequence, streamID: playID, checkpoint: &p, tracks: tracks, err: err})
	}()
}

// discardOfflineResume respects a new explicitly selected playback queue instead of later restoring stale music.
func (u *UI) discardOfflineResume() {
	u.offlineAuto.resume = nil
	u.offlineAuto.generation++
	u.offlineAuto.polling = false
}
