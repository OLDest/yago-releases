package offline

import (
	"errors"
	"sort"
	"time"
	"yago/internal/music"
)

// AvailableTracks returns distinct playable app-owned songs in playlist order for automatic offline playback.
func (l *Library) AvailableTracks() []music.Track {
	l.mu.Lock()
	defer l.mu.Unlock()
	seen := map[music.ID]bool{}
	out := make([]music.Track, 0)
	for _, playlist := range l.data.Playlists {
		for _, id := range playlist.Tracks {
			if seen[id] {
				continue
			}
			seen[id] = true
			if _, saved, err := l.resolveLocked(id); err == nil {
				out = append(out, saved.Track)
				if len(out) == 2000 {
					return out
				}
			}
		}
	}
	return out
}

// copyManifest owns the collections that maintenance may mutate before an atomic metadata commit.
func copyManifest(value manifest) manifest {
	out := value
	out.Tracks = make(map[music.ID]Saved, len(value.Tracks))
	for id, saved := range value.Tracks {
		out.Tracks[id] = saved
	}
	out.Playlists = append([]Playlist(nil), value.Playlists...)
	for i := range out.Playlists {
		out.Playlists[i].Tracks = append([]music.ID(nil), value.Playlists[i].Tracks...)
	}
	out.Garbage = append([]music.ID(nil), value.Garbage...)
	out.GarbageFiles = append([]string(nil), value.GarbageFiles...)
	return out
}

// forgetLocked removes memberships before scheduling only app-owned audio files for garbage collection.
func (l *Library) forgetLocked(id music.ID) {
	saved, ok := l.data.Tracks[id]
	if !ok {
		return
	}
	delete(l.data.Tracks, id)
	for i := range l.data.Playlists {
		ids := l.data.Playlists[i].Tracks
		out := make([]music.ID, 0, len(ids))
		for _, current := range ids {
			if current != id {
				out = append(out, current)
			}
		}
		l.data.Playlists[i].Tracks = out
	}
	if saved.Filename != "" {
		l.data.GarbageFiles = append(l.data.GarbageFiles, saved.Filename)
	} else {
		l.data.Garbage = append(l.data.Garbage, id)
	}
}

// DeletePlaylist clears the default collection or deletes a custom collection, keeping shared audio files.
func (l *Library) DeletePlaylist(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	old := copyManifest(l.data)
	at := -1
	for i := range l.data.Playlists {
		if l.data.Playlists[i].ID == id {
			at = i
			break
		}
	}
	if at < 0 {
		return errors.New("плейлист не найден")
	}
	tracks := append([]music.ID(nil), l.data.Playlists[at].Tracks...)
	if id == DefaultID {
		l.data.Playlists[at].Tracks = nil
	} else {
		l.data.Playlists = append(l.data.Playlists[:at], l.data.Playlists[at+1:]...)
	}
	for _, track := range tracks {
		used := false
		for _, p := range l.data.Playlists {
			if contains(p.Tracks, track) {
				used = true
				break
			}
		}
		if !used {
			l.forgetLocked(track)
		}
	}
	if err := l.writeLocked(); err != nil {
		l.data = old
		return err
	}
	if l.cleanGarbageLocked() {
		_ = l.writeLocked()
	}
	return nil
}

// Protect keeps current, fading and preloaded songs out of automatic cache eviction.
func (l *Library) Protect(ids ...music.ID) {
	protected := make(map[music.ID]bool, len(ids))
	for _, id := range ids {
		if id != "" {
			protected[id] = true
		}
	}
	l.protectionMu.Lock()
	l.protected = protected
	l.protectionMu.Unlock()
}

// IDs snapshots stored membership without file I/O so completed maintenance can reconcile a playback queue.
func (l *Library) IDs() []music.ID {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]music.ID, 0, len(l.data.Tracks))
	for id := range l.data.Tracks {
		out = append(out, id)
	}
	return out
}

// Touch records a real playback start; maintenance uses it rather than download date for LRU order.
func (l *Library) Touch(id music.ID) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	saved, ok := l.data.Tracks[id]
	if !ok {
		return nil
	}
	old := saved
	saved.LastPlayed = time.Now().Unix()
	l.data.Tracks[id] = saved
	if err := l.writeLocked(); err != nil {
		l.data.Tracks[id] = old
		return err
	}
	return nil
}

// Limit reports the persisted downloaded-audio budget; zero means unlimited.
func (l *Library) Limit() int64 { l.mu.Lock(); defer l.mu.Unlock(); return l.data.LimitBytes }

// SetLimit persists a new budget and evicts only unprotected app-owned songs when necessary.
func (l *Library) SetLimit(bytes int64) error {
	if bytes < 0 {
		return errors.New("неверный лимит места")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	old := copyManifest(l.data)
	l.data.LimitBytes = bytes
	var total int64
	for _, saved := range l.data.Tracks {
		total += saved.Size
	}
	if bytes > 0 && total > bytes {
		if err := l.reserveSpaceLocked(0); err != nil {
			l.data = old
			return err
		}
		return nil
	}
	if err := l.writeLocked(); err != nil {
		l.data = old
		return err
	}
	return nil
}

// reserveSpaceLocked commits LRU removals before reclaiming files; a failed commit preserves all audio.
func (l *Library) reserveSpaceLocked(extra int64) error {
	if l.data.LimitBytes == 0 {
		return nil
	}
	var total int64
	var candidates []music.ID
	l.protectionMu.Lock()
	protected := l.protected
	l.protectionMu.Unlock()
	for id, saved := range l.data.Tracks {
		total += saved.Size
		if !protected[id] {
			candidates = append(candidates, id)
		}
	}
	if extra > l.data.LimitBytes {
		return errors.New("трек превышает установленный лимит места")
	}
	if total+extra <= l.data.LimitBytes {
		return nil
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := l.data.Tracks[candidates[i]], l.data.Tracks[candidates[j]]
		x, y := a.LastPlayed, b.LastPlayed
		if x == 0 {
			x = a.AddedAt
		}
		if y == 0 {
			y = b.AddedAt
		}
		if x == y {
			return candidates[i] < candidates[j]
		}
		return x < y
	})
	old := copyManifest(l.data)
	for _, id := range candidates {
		if total+extra <= l.data.LimitBytes {
			break
		}
		total -= l.data.Tracks[id].Size
		l.forgetLocked(id)
	}
	if total+extra > l.data.LimitBytes {
		l.data = old
		return errors.New("лимит занят используемыми треками; увеличьте его")
	}
	if err := l.writeLocked(); err != nil {
		l.data = old
		return err
	}
	if l.cleanGarbageLocked() {
		_ = l.writeLocked()
	}
	return nil
}
