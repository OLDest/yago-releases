package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"yago/internal/audio"
	"yago/internal/music"
)

// TestMediaPlayImmediatelyAfterPause exercises both a stale player snapshot and an acknowledged pause.
func TestMediaPlayImmediatelyAfterPause(t *testing.T) {
	fixture := os.Getenv("YAGO_TEST_MP3")
	if fixture == "" {
		t.Skip("YAGO_TEST_MP3 required")
	}
	reachedPlaying := make(chan struct{})
	releasePlayer := make(chan struct{})
	var unblock sync.Once
	release := func() { unblock.Do(func() { close(releasePlayer) }) }
	var player *audio.Player
	firstPlaying := true
	player = audio.New(filepath.Join(t.TempDir(), "audio"), func() {
		if firstPlaying && player.Snapshot().Playing {
			firstPlaying = false
			close(reachedPlaying)
			<-releasePlayer
		}
	})
	defer player.Close()
	defer release()
	track := music.Track{ID: "test-track", Title: "Media buttons"}
	u := &UI{player: player, current: track, queue: []music.Track{track}}
	u.playID = player.PlayFileAt(fixture, 0, false)
	select {
	case <-reachedPlaying:
	case <-time.After(4 * time.Second):
		t.Fatal("test fixture did not play", player.Snapshot())
	}

	// Submit the same commands as Android's pause/play callbacks while the
	// player still reports Playing. Keep the audio actor blocked until both arrive.
	u.mediaCommand("pause")
	if !player.Snapshot().Playing || !u.pauseRequested {
		t.Fatal("failed to reproduce the stale snapshot")
	}
	sentAt := time.Now()
	u.mediaCommand("play")
	release()

	wait := func(label string, ready func(audio.Snapshot) bool) audio.Snapshot {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			s := player.Snapshot()
			if s.Error != "" {
				t.Fatal(s.Error)
			}
			if s.ID == u.playID && ready(s) {
				return s
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("%s timed out: %+v", label, player.Snapshot())
		return audio.Snapshot{}
	}
	// Require advancing playback so the pre-pause snapshot cannot pass.
	wait("Play while the pause snapshot is stale", func(s audio.Snapshot) bool {
		return s.Playing && !s.Paused && s.Position > 0
	})
	t.Logf("Play submitted before pause update: position advanced within %v", time.Since(sentAt))

	for i := 0; i < 5; i++ {
		u.mediaCommand("pause")
		wait("Pause", func(s audio.Snapshot) bool { return s.Paused && !s.Playing })
		sentAt = time.Now()
		u.mediaCommand("play")
		wait("Play immediately after acknowledged pause", func(s audio.Snapshot) bool { return s.Playing && !s.Paused })
		t.Logf("Play after pause #%d: %v", i+1, time.Since(sentAt))
	}
}
