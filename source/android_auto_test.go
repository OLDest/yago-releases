//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
	"yago/internal/music"
)

type autoBackend struct {
	music.Backend
	tracks          []music.Track
	owner, playlist music.ID
}

func (b *autoBackend) Stream(context.Context, music.Track, music.Quality) (music.StreamInfo, error) {
	return music.StreamInfo{}, errors.New("offline test resolver")
}

func (b *autoBackend) Likes(context.Context, music.ID) ([]music.Track, error) { return b.tracks, nil }
func (b *autoBackend) Playlist(_ context.Context, owner, id music.ID) ([]music.Track, error) {
	b.owner, b.playlist = owner, id
	return b.tracks, nil
}
func autoTestRequest(t *testing.T, u *UI, target autoTarget, play bool) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"request": "test", "id": autoID(target), "play": play})
	if !u.autoCommand("auto:" + string(b)) {
		t.Fatal("command rejected")
	}
}
func autoTestComplete(t *testing.T, u *UI) {
	t.Helper()
	select {
	case f := <-u.up.events:
		f()
	case <-time.After(2 * time.Second):
		t.Fatal("car request stalled")
	}
}
func TestAutoIDsPreserveOwnerAndProvider(t *testing.T) {
	want := autoTarget{Kind: "playlist", Owner: "zvuk-owner/中文", ID: "zvuk-12:3", Track: "zvuk-34"}
	got, e := autoDecode(autoID(want))
	if e != nil || got != want {
		t.Fatal(got, e)
	}
	for _, id := range []string{"", "!", autoID(autoTarget{Kind: "unknown"})} {
		if _, e := autoDecode(id); e == nil {
			t.Fatal("accepted invalid ID", id)
		}
	}
}
func TestAutoBrowsePreservesCurrentQueue(t *testing.T) {
	u := serviceTestUI(t)
	b := &autoBackend{tracks: []music.Track{{ID: "new", Title: "New"}}}
	u.services.enabled = false
	u.api = &music.API{Backend: b}
	u.up.events = make(chan func(), 4)
	u.queue = []music.Track{{ID: "playing"}}
	u.session = "existing-wave"
	u.isWave = true
	autoTestRequest(t, u, autoTarget{Kind: "likes"}, false)
	autoTestComplete(t, u)
	if len(u.queue) != 1 || u.queue[0].ID != "playing" || !u.isWave || u.session != "existing-wave" {
		t.Fatal("browsing changed playback")
	}
}
func TestAutoPlaylistUsesOwnerAndRejectsStalePlay(t *testing.T) {
	u := serviceTestUI(t)
	b := &autoBackend{tracks: []music.Track{{ID: "new"}}}
	u.services.enabled = false
	u.api = &music.API{Backend: b}
	u.up.events = make(chan func(), 4)
	u.queue = []music.Track{{ID: "old"}}
	autoTestRequest(t, u, autoTarget{Kind: "playlist", Owner: "other-owner", ID: "list"}, true)
	u.autoSequence++ // A newer transport command wins over an in-flight load.
	autoTestComplete(t, u)
	if b.owner != "other-owner" || b.playlist != "list" || u.queue[0].ID != "old" {
		t.Fatal("routing or stale selection", b, u.queue)
	}
}
func TestAutoAccountSwitchRejectsResult(t *testing.T) {
	u := serviceTestUI(t)
	u.services.enabled = false
	u.api = &music.API{Backend: &autoBackend{tracks: []music.Track{{ID: "new"}}}}
	u.up.events = make(chan func(), 4)
	u.queue = []music.Track{{ID: "old"}}
	autoTestRequest(t, u, autoTarget{Kind: "likes"}, true)
	u.account.UID = "different"
	autoTestComplete(t, u)
	if u.queue[0].ID != "old" {
		t.Fatal("previous account changed queue")
	}
}

func TestAutoPauseCancelsPendingWave(t *testing.T) {
	u := serviceTestUI(t)
	cancelled := false
	u.libraryCancel = func() { cancelled = true }
	u.autoWaveRequest = "play:1"
	generation := u.gen
	u.mediaCommand("pause")
	if !cancelled || u.autoWaveRequest != "" || u.gen <= generation {
		t.Fatal("paused car wave could still start playback")
	}
}

func TestAutoSelectedTrackStartsSharedQueue(t *testing.T) {
	u := serviceTestUI(t)
	b := &autoBackend{tracks: []music.Track{{ID: "first"}, {ID: "selected"}}}
	u.services.enabled = false
	u.api = &music.API{Backend: b}
	u.up.events = make(chan func(), 4)
	u.queueOffline = true
	autoTestRequest(t, u, autoTarget{Kind: "playlist", Owner: "owner", ID: "list", Track: "selected"}, true)
	autoTestComplete(t, u)
	if len(u.queue) != 2 || u.current.ID != "selected" || u.index != 1 || u.queueOffline || u.isWave || u.playID == 0 {
		t.Fatal("selected track did not reach shared player", u.current, u.index, u.playID)
	}
}
