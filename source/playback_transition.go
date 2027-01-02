package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"yago/internal/audio"
	"yago/internal/music"
)

func (u *UI) audioKey(t music.Track) string {
	if music.IsMTS(t.ID) && !u.queueOffline {
		return fmt.Sprintf("%s|%d|%s|%p", t.ID, u.quality, u.mts.account.UID, u.mts.client)
	}
	var provider any = u.api
	if api := u.trackPlaybackAPI(t.ID); api != nil {
		provider = api
		if api.Backend != nil {
			provider = api.Backend
		}
	}
	return fmt.Sprintf("%s|%d|%t|%s|%p", t.ID, u.quality, u.queueOffline, u.account.UID, provider)
}

// prepareNext warms one upcoming song unless the online queue will resume at this track's end.
func (u *UI) prepareNext(s audio.Snapshot) {
	if !s.Playing || s.Paused || s.ID != u.playID || u.pauseRequested || u.stopped || u.qualitySwitching || u.progress.Dragging() {
		return
	}
	if u.onlineResumeReady() {
		// A crossfade into another downloaded song would consume the track boundary.
		return
	}
	next := u.nextIndex()
	if next < 0 {
		return
	}
	t := u.queue[next]
	if music.IsMTS(t.ID) && demo {
		return
	}
	key := u.audioKey(t)
	if key != u.preloadRequested {
		u.protectOffline()
		u.preloadRequested = key
		if u.queueOffline {
			if music.IsLocal(t.ID) {
				u.player.Preload(key, nil, t.LocalURI, "")
				return
			}
			if u.off.library == nil {
				return
			}
			path, saved, err := u.off.library.Resolve(t.ID)
			if err == nil {
				u.player.Preload(key, nil, path, saved.SHA256)
			}
		} else if demo {
			if demoURL != "" {
				u.player.Preload(key, func(context.Context) (string, error) { return demoURL, nil }, "", "")
			}
		} else if api := u.streamProvider(t.ID); api != nil {
			q := u.quality
			u.player.Preload(key, func(ctx context.Context) (string, error) {
				info, err := api.Stream(ctx, t, q)
				if err == nil {
					metadata := info
					metadata.URL = ""
					u.emit(event{kind: "preload-info", preloadKey: key, preloadInfo: metadata})
				}
				return info.URL, err
			}, "", "")
		}
	}
	remaining := float64(u.current.DurationMS)/1000 - s.Position
	if u.current.DurationMS > 0 && remaining > 0 && remaining <= audio.Crossfade.Seconds() && s.WarmKey == key && !u.advancePending {
		u.fadeDuration = time.Duration(remaining * float64(time.Second))
		u.advancePending = true
		u.advance(true)
		u.fadeDuration = 0
	}
}

func seekPosition(value float32, total float64) float64 {
	if total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) || math.IsNaN(float64(value)) {
		return 0
	}
	return math.Max(0, math.Min(total-.25, float64(value)*total))
}

func (u *UI) seekBar(gtx layout.Context) layout.Dimensions {
	s := u.player.Snapshot()
	valid := u.current.DurationMS > 0 && s.ID == u.playID && s.ID != 0 && !u.stopped
	changed := u.progress.Update(gtx)
	if changed && valid {
		u.progressPending = true
	}
	if u.progressPlayID != u.playID {
		u.progressPending = false
		u.progressPlayID = u.playID
	}
	if u.progressPending && !u.progress.Dragging() && valid {
		u.seekTo(seekPosition(u.progress.Value, float64(u.current.DurationMS)/1000))
		u.progressPending = false
	}
	if !u.progress.Dragging() && !u.progressPending && !changed {
		u.progress.Value = 0
		if valid {
			u.progress.Value = max(0, min(1, float32(s.Position/(float64(u.current.DurationMS)/1000))))
		}
	}
	if !valid {
		gtx = gtx.Disabled()
	}
	p := material.Slider(u.theme, &u.progress)
	p.Color = accent
	p.FingerSize = unit.Dp(24)
	return p.Layout(gtx)
}

func (u *UI) seekTo(seconds float64) {
	u.preloadRequested = ""
	u.requestedOffset = max(0, seconds)
	u.services.listening.last = time.Time{}
	u.player.Seek(u.requestedOffset)
}
