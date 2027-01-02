package main

import (
	"context"
	"slices"

	"yago/internal/mts"
	"yago/internal/music"
	"yago/internal/store"
)

// The player only needs a stream resolver. Never borrow the active profile
// for MTS, including preloading, quality changes and restored queues.
type trackStreamer interface {
	Stream(context.Context, music.Track, music.Quality) (music.StreamInfo, error)
}

func (u *UI) streamProvider(id music.ID) trackStreamer {
	if music.IsMTS(id) {
		if u.mts.client == nil || !mts.ValidID(u.mts.account.UID) || !mts.ValidID(id) {
			return nil
		}
		return u.mts.client
	}
	if api := u.trackPlaybackAPI(id); api != nil {
		return api
	}
	return nil
}

func isMTSList(tracks []music.Track) bool {
	return len(tracks) != 0 && !slices.ContainsFunc(tracks, func(t music.Track) bool { return !music.IsMTS(t.ID) })
}

func (u *UI) playMTS(index int) {
	p := u.mts.panel
	if p == nil || index < 0 || index >= len(p.data.tracks) {
		return
	}
	t := p.data.tracks[index]
	if !music.IsMTS(t.ID) || u.streamProvider(t.ID) == nil {
		p.message = "Подключите МТС Музыку заново"
		return
	}
	if u.blocked(t) {
		p.message = "Трек или исполнитель заблокирован"
		return
	}

	u.feedback("skip")
	u.closeMTS()
	u.navigateInterface("library")
	u.cancelLibrary()
	u.cancelWaveRefresh()
	u.discardOfflineResume()
	u.gen++
	u.autoSequence++
	if u.autoWaveRequest != "" {
		autoReply(u.autoWaveRequest, nil, nil)
		u.autoWaveRequest = ""
	}
	u.busy, u.qualityMenuOpen = false, false
	u.isWave, u.queueOffline, demo = false, false, false
	u.session, u.batch = "", ""
	u.waveContexts = nil
	u.offlineQueuePlaylist = ""
	u.page, u.section, u.title, u.status = "tracks", sectionExplore, "МТС Музыка", ""
	u.mts.selection = mtsPage{action: p.data.action, query: p.data.query, page: p.data.page, more: p.data.more}
	u.queue = p.data.tracks
	u.setTracks(u.queue)
	u.resetOrder(index)
	u.start(index)
}

// Detaching a secondary account must not stop a different provider's audio.
func (u *UI) detachMTS() {
	for id := range u.trackFeedback.liked {
		if music.IsMTS(id) {
			delete(u.trackFeedback.liked, id)
		}
	}
	if music.IsMTS(u.current.ID) {
		u.cancelQualityChange()
		if u.player != nil {
			u.player.Stop()
		}
		u.playID, u.playSourceKey, u.preloadRequested, u.preloadInfoKey = 0, "", "", ""
		u.preloadInfo = music.StreamInfo{}
		u.serviceActive, u.stopped, u.advancePending = false, true, false
		u.current, u.index, u.queue, u.order = music.Track{}, -1, nil, nil
		u.streamCodec, u.streamBitrate, u.qualities = "", 0, nil
		u.failedTracks, u.restoringPlayback, u.reloadingBest = 0, false, false
		u.qualityMenuOpen = false
		u.clearPlayback()
	} else if u.pendingPlayback != nil && music.IsMTS(u.pendingPlayback.Owner) {
		u.clearPlayback()
	} else if u.current.ID == "" && u.pendingPlayback == nil && stateDir != "" {
		// A primary profile switch can leave only the on-disk checkpoint.
		if p, err := store.LoadPlayback(stateDir); err == nil && music.IsMTS(p.Owner) {
			u.clearPlayback()
		}
	}
	if isMTSList(u.tracks) {
		u.setTracks(nil)
		u.page, u.title = "home", "Музыка для вас"
	}
	u.navigation = slices.DeleteFunc(u.navigation, func(s navigationSnapshot) bool {
		return isMTSList(s.tracks)
	})
	if music.IsMTS(u.shell.actionTrack.ID) {
		u.shell.actionTrack = music.Track{}
		u.closeMenu()
	}
}
