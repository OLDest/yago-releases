package main

import (
	"context"
	"strconv"
	"time"

	"yago/internal/audio"
	"yago/internal/music"
)

func ratingLabel(n uint8) string {
	if n == 0 {
		return "Оценить трек на сервере…"
	}
	return "Оценка на сервере · " + strconv.Itoa(int(n)) + " из 5"
}

func (u *UI) serverRatingMenu(id music.ID) {
	t := u.shell.actionTrack
	if t.ID != id || u.serverForID(id) == nil {
		return
	}
	entries := make([]menuEntry, 0, 6)
	for n := 5; n >= 0; n-- {
		val := strconv.Itoa(n)
		label := val + " из 5"
		if n == 0 {
			label = "Снять оценку"
		}
		entries = append(entries, menuEntry{Label: label, Action: "server-set-rating", ID: id, Seed: val, Selected: t.UserRating == uint8(n)})
	}
	u.showMenu("actions", entries)
}

func (u *UI) rateServerTrack(x menuEntry) {
	c := u.serverForID(x.ID)
	stars, err := strconv.Atoi(x.Seed)
	if c == nil || !u.serverVisible() || (!u.waveMixed() && c != u.activeServer()) || err != nil || stars < 0 || stars > 5 || u.shell.actionTrack.ID != x.ID {
		return
	}
	if u.disc.pending {
		u.status = "Дождитесь предыдущего отклика"
		return
	}
	u.closeMenu()
	u.disc.pending = true
	u.disc.pendingID++
	seq, ctx := u.disc.pendingID, u.ctx
	go func() {
		err := c.SetRating(ctx, x.ID, stars)
		u.emit(event{kind: "server-rating", featureID: seq, feedbackTrack: x.ID, serverRating: uint8(stars), err: err})
	}()
}

func (u *UI) serverRatingReady(e event) {
	if e.featureID != u.disc.pendingID {
		return
	}
	u.disc.pending = false
	if e.err != nil {
		u.status = "Сервер не принял оценку. " + e.err.Error()
		return
	}
	if u.current.ID == e.feedbackTrack {
		u.current.UserRating = e.serverRating
	}
	for _, list := range [][]music.Track{u.tracks, u.queue, u.disc.result.Tracks, u.waveTracks} {
		for i := range list {
			if list[i].ID == e.feedbackTrack {
				list[i].UserRating = e.serverRating
			}
		}
	}
	u.status = "Оценка сохранена"
	if e.serverRating == 0 {
		u.status = "Оценка снята"
	}
}

type serverListening struct {
	id             music.ID
	started, last  time.Time
	offset, played float64
	submitted      bool
}

func (s *serverListening) count(now time.Time, pos, duration float64, playing bool) (notify, submit bool) {
	if !playing {
		s.last = time.Time{}
		s.offset = pos
		return
	}
	if s.started.IsZero() {
		s.started = now
		notify = true
	}
	// Count decoded time, not the amount skipped with a seek.
	delta := pos - s.offset
	if !s.last.IsZero() && delta > 0 && delta <= now.Sub(s.last).Seconds()+0.5 {
		s.played += delta
	}
	s.last, s.offset = now, pos
	threshold := 240.0
	if duration > 0 {
		threshold = min(threshold, duration/2)
	}
	if !s.submitted && s.played >= threshold {
		s.submitted = true
		submit = true
	}
	return
}

func (u *UI) reportServerPlayback(snapshot audio.Snapshot) {
	id := u.current.ID
	if !music.IsSubsonic(id) || snapshot.ID != u.playID || snapshot.Loading || snapshot.Error != "" {
		return
	}
	client := u.serverForID(id)
	if client == nil {
		return
	}
	s := &u.services.listening
	if s.id != id {
		*s = serverListening{id: id}
	}
	notify, submit := s.count(time.Now(), snapshot.Position, float64(u.current.DurationMS)/1000, (snapshot.Playing || snapshot.Ended) && !snapshot.Paused && !u.pauseRequested && !u.stopped)
	if !notify && !submit {
		return
	}
	ctx, started := u.ctx, s.started
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		// Scrobbling is best effort. A connection error must not stop playback.
		_ = client.Scrobble(ctx, id, started, submit)
	}()
}
