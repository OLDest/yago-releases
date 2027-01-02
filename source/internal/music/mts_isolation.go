package music

import (
	"slices"
	"strings"
)

// The independent MTS client removes this prefix only inside its own session.
// Reject even malformed prefixed IDs before choosing another account.
func IsMTS(id ID) bool { return strings.HasPrefix(string(id), "mts-") }

// IDs also occur as track:album, track:<id> and other radio seeds.
func mtsRef(ref string) bool {
	return IsMTS(ID(ref)) || strings.Contains(ref, ":mts-")
}

func (a *API) handlesMTS() bool {
	if s, ok := a.Backend.(*Services); ok {
		return s.MTS != nil
	}
	_, ok := a.Backend.(interface{ MTSBackend() })
	return ok
}

func (a *API) foreignID(id ID) bool {
	return mtsRef(string(id)) && !a.handlesMTS() || a.Backend == nil && foreignToYandex(id)
}

func (a *API) foreignTrack(t Track) bool {
	if a.foreignID(t.ID) {
		return true
	}
	for _, album := range t.Albums {
		if mtsRef(string(album.ID)) && (!IsMTS(t.ID) || !a.handlesMTS()) {
			return true
		}
	}
	for _, artist := range t.Artists {
		if mtsRef(string(artist.ID)) && (!IsMTS(t.ID) || !a.handlesMTS()) {
			return true
		}
	}
	return false
}

// Recent plays are optional when starting a wave. Keep the other providers'
// hints in order, without modifying the caller's queue or copying it normally.
func withoutMTS(queue []string) []string {
	if i := slices.IndexFunc(queue, mtsRef); i >= 0 {
		out := make([]string, i, len(queue)-1)
		copy(out, queue[:i])
		for _, id := range queue[i+1:] {
			if !mtsRef(id) {
				out = append(out, id)
			}
		}
		return out
	}
	return queue
}
