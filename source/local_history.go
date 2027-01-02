package main

import (
	"context"
	"time"
	"yago/internal/music"
	"yago/internal/store"
)

// recordPlayedHistory saves provider playback locally and keeps device document identifiers out of provider history.
func (u *UI) recordPlayedHistory() {
	if music.IsLocal(u.current.ID) {
		return
	}
	if u.player == nil || u.current.ID == "" || u.historyPlayID == u.playID {
		return
	}
	s := u.player.Snapshot()
	if s.ID != u.playID || !s.Playing || s.Position < .5 {
		return
	}
	owner := u.historyOwner(u.current.ID)
	if owner == "" {
		return
	}
	u.historyPlayID = u.playID
	_ = store.RecordHistory(stateDir, owner, u.current, time.Now())
}
func (u *UI) readLocalHistory(serverTracks map[music.ID]music.Track) []music.HistoryRef {
	var out []music.HistoryRef
	for _, owner := range u.historyOwners() {
		items, e := store.LoadHistory(stateDir, owner)
		if e != nil {
			continue
		}
		var part []music.HistoryRef
		for _, h := range items {
			if music.IsSubsonic(h.Track.ID) {
				if owner != u.historyOwner(h.Track.ID) {
					continue
				}
				if serverTracks != nil {
					serverTracks[h.Track.ID] = h.Track
				}
			}
			ref := music.HistoryRef{ID: h.Track.ID, Date: h.At.Format(time.RFC3339Nano)}
			if len(h.Track.Albums) > 0 {
				ref.AlbumID = h.Track.Albums[0].ID
			}
			part = append(part, ref)
		}
		out = music.MergeHistory(out, part, 400)
	}
	return out
}

// Server history is local. Reuse the metadata already read from disk instead
// of issuing up to one getSong request per item every time a page opens.
func historyPage(ctx context.Context, api *music.API, refs []music.HistoryRef, page int, cached map[music.ID]music.Track) ([]music.Track, bool, error) {
	if len(cached) == 0 || page < 0 || page > 1000 {
		return api.HistoryTracks(ctx, refs, page)
	}
	start := min(page*music.PageSize, len(refs))
	end := min(start+music.PageSize, len(refs))
	rows := refs[start:end]
	remote := make([]music.HistoryRef, 0, len(rows))
	for _, ref := range rows {
		if _, ok := cached[ref.ID]; !ok {
			remote = append(remote, ref)
		}
	}
	var err error
	if len(remote) > 0 {
		tracks, _, e := api.HistoryTracks(ctx, remote, 0)
		err = e
		if e != nil && len(remote) < len(rows) && !music.IsPartialLibrary(e) && ctx.Err() == nil {
			err = &music.PartialLibraryError{Err: e}
		}
		for _, track := range tracks {
			cached[track.ID] = track
		}
	}
	out := make([]music.Track, 0, len(rows))
	for _, ref := range rows {
		if track, ok := cached[ref.ID]; ok {
			out = append(out, track)
		}
	}
	return out, end < len(refs), err
}
