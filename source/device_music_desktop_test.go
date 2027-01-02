//go:build windows || (linux && !android)

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"yago/internal/audio"
	"yago/internal/music"
)

// Synthetic headers only. No device, song, account or live picker required.
func writeDeviceFixture(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 417)
	copy(data, []byte{0xff, 0xfb, 0x90, 0})
	if strings.EqualFold(filepath.Ext(name), ".flac") {
		data = make([]byte, 42)
		copy(data, "fLaC")
		data[4], data[7] = 0x80, 34
		binary.BigEndian.PutUint64(data[18:], 44100<<44|44100)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDesktopMusicScan(t *testing.T) {
	root := t.TempDir()
	const title = "Трек #1 🎵"
	second := writeDeviceFixture(t, root, "Я/"+title+".fLaC")
	first := writeDeviceFixture(t, root, "А/"+title+".MP3")
	writeDeviceFixture(t, root, "not-music.txt")
	writeDeviceFixture(t, root, "song.mp3.part")
	if err := os.WriteFile(filepath.Join(root, "empty.mp3"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(first, 0444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(first, 0600) })
	before, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	e := scanDeviceFolder(t.Context(), root)
	if e.err != nil || len(e.tracks) != 2 || e.message != deviceSummary(2, false, 1) {
		t.Fatalf("scan = %d tracks, %q, %v", len(e.tracks), e.message, e.err)
	}
	for i, path := range []string{first, second} {
		track := e.tracks[i]
		if !music.IsLocal(track.ID) || track.LocalURI != path || track.Title != title ||
			len(track.Artists) != 1 || track.Artists[0].Name != filepath.Base(filepath.Dir(path)) || track.DurationMS <= 0 {
			t.Fatalf("track %d = %+v", i, track)
		}
	}
	if e.tracks[0].ID == e.tracks[1].ID {
		t.Fatal("duplicate titles need distinct IDs")
	}
	again := scanDeviceFolder(t.Context(), root)
	if len(again.tracks) != 2 || again.tracks[0].ID != e.tracks[0].ID || again.tracks[1].ID != e.tracks[1].ID {
		t.Fatal("track IDs changed on rescan")
	}
	after, err := os.ReadFile(first)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("changed read-only file, %v", err)
	}
	if info, err := os.Stat(first); err != nil || info.Mode().Perm()&0200 != 0 {
		t.Fatal("lost read-only mode")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if e := scanDeviceFolder(ctx, root); !errors.Is(e.err, context.Canceled) || len(e.tracks) != 0 {
		t.Fatalf("canceled scan returned %d tracks, %v", len(e.tracks), e.err)
	}
	if e := scanDeviceFolder(t.Context(), "relative"); e.err == nil {
		t.Fatal("accepted relative path")
	}
}

func TestDesktopMusicSkipLinks(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	outside := writeDeviceFixture(t, other, "outside.mp3")
	for name, target := range map[string]string{"linked.mp3": outside, "external": other, "loop": root} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	if e := scanDeviceFolder(t.Context(), root); e.err != nil || len(e.tracks) != 0 || e.message != deviceSummary(0, false, 0) {
		t.Fatalf("followed symlink: %q, %v", e.message, e.err)
	}
}

func TestDesktopMusicLimits(t *testing.T) {
	t.Run("tracks", func(t *testing.T) {
		root := t.TempDir()
		for i := 0; i <= maxDeviceTracks; i++ {
			writeDeviceFixture(t, root, fmt.Sprintf("%04d.mp3", i))
		}
		e := scanDeviceFolder(t.Context(), root)
		if e.err != nil || len(e.tracks) != maxDeviceTracks || e.message != deviceSummary(maxDeviceTracks, true, 0) {
			t.Fatalf("track limit = %d tracks, %q, %v", len(e.tracks), e.message, e.err)
		}
	})
	t.Run("directories", func(t *testing.T) {
		root := t.TempDir()
		for i := 0; i <= maxDeviceDirs; i++ {
			if err := os.Mkdir(filepath.Join(root, fmt.Sprintf("%04d", i)), 0700); err != nil {
				t.Fatal(err)
			}
		}
		if e := scanDeviceFolder(t.Context(), root); e.err != nil || e.message != deviceSummary(0, true, 0) {
			t.Fatalf("directory limit = %q, %v", e.message, e.err)
		}
	})
}

func TestDesktopMusicRememberAndReplace(t *testing.T) {
	withPlaybackDemo(t)
	demo = false
	a, b := t.TempDir(), t.TempDir()
	first := writeDeviceFixture(t, a, "начало.mp3")
	second := writeDeviceFixture(t, b, "next.flac")
	u := &UI{gen: 2, busy: true, page: "tracks", current: music.Track{ID: "playing"}}
	u.queue = []music.Track{u.current}
	read := func(change bool, path string) event {
		t.Helper()
		e := readDesktopMusic(t.Context(), stateDir, change, func(context.Context) (string, error) {
			return path, nil
		})
		e.gen = u.gen
		return e
	}
	check := func(folder, track string) {
		t.Helper()
		saved, err := os.ReadFile(filepath.Join(stateDir, "device-folder"))
		if err != nil || string(saved) != folder || !u.isDeviceMusicView() || u.shell.tab != "library" ||
			len(u.tracks) != 1 || u.tracks[0].LocalURI != track || len(u.off.actions) != 0 {
			t.Fatalf("saved %q, tracks %+v, %v", saved, u.tracks, err)
		}
		if u.current.ID != "playing" || len(u.queue) != 1 || u.queue[0].ID != "playing" {
			t.Fatal("browsing replaced the playing queue")
		}
	}
	stale := read(false, b)
	stale.gen--
	u.handle(stale)
	if _, err := os.Stat(filepath.Join(stateDir, "device-folder")); !errors.Is(err, os.ErrNotExist) || !u.busy || u.page != "tracks" {
		t.Fatal("stale result persisted or changed the view")
	}
	u.handle(read(false, a))
	check(a, first)
	e := readDesktopMusic(t.Context(), stateDir, false, func(context.Context) (string, error) {
		t.Fatal("present folder prompted again")
		return "", nil
	})
	if e.err != nil || len(e.tracks) != 1 || e.tracks[0].LocalURI != first {
		t.Fatal("saved folder did not reopen")
	}
	for _, path := range []string{"", filepath.Join(b, "missing")} {
		u.busy = true
		u.handle(read(true, path))
		if u.busy {
			t.Fatal("failed or canceled selection left busy state")
		}
		check(a, first)
	}
	u.handle(read(true, b))
	check(b, second)
	if err := os.Rename(b, filepath.Join(filepath.Dir(b), "moved")); err != nil {
		t.Fatal(err)
	}
	u.handle(read(false, a))
	check(a, first)
}

func TestDesktopMusicRestoreStoppedQueue(t *testing.T) {
	withPlaybackDemo(t)
	demo = false
	root := t.TempDir()
	writeDeviceFixture(t, root, "1.mp3")
	path := writeDeviceFixture(t, root, "2/Музыка #1.flac")
	e := scanDeviceFolder(t.Context(), root)
	if e.err != nil || len(e.tracks) != 2 {
		t.Fatalf("scan = %d tracks, %v", len(e.tracks), e.err)
	}
	u := demoPlaybackUI(t)
	u.handle(e)
	u.queue = u.tracks
	u.current = u.queue[u.index]
	u.queueOffline, u.offlineQueuePlaylist = true, u.off.view
	u.stopped = true
	u.savePlayback(true)
	v := &UI{player: audio.New(filepath.Join(t.TempDir(), "audio"), nil)}
	t.Cleanup(v.player.Close)
	v.initPlaybackRestore()
	if !v.stopped || !v.queueOffline || v.offlineQueuePlaylist != deviceMusicPlaylist || !v.isDeviceMusicView() ||
		v.shell.tab != "library" || v.title != deviceMusicTitle || v.current.LocalURI != path || v.index != 1 ||
		!v.shuffled || !slices.Equal(v.order, []int{1, 0}) || v.player.Snapshot().ID != 0 {
		t.Fatalf("restore: %q, %q, %v", v.status, v.current.LocalURI, v.order)
	}
	for _, list := range [][]music.Track{v.queue, v.tracks} {
		if len(list) != 2 || list[0].ID != e.tracks[0].ID || list[1].LocalURI != path {
			t.Fatalf("restored list = %+v", list)
		}
	}
}
