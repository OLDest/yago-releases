package offline

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"yago/internal/music"
)

func TestSubsonicOffline(t *testing.T) {
	// Synthetic MP3 frames with empty side information and no audio signal.
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0})
	raw := bytes.Repeat(frame, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/download.view" {
			t.Error("followed redirect or stream URL")
			return
		}
		if r.Header.Get("User-Agent") != "YaGo" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected headers")
		}
		switch r.URL.Query().Get("id") {
		case "redirect":
			http.Redirect(w, r, "/unexpected", http.StatusFound)
			return
		case "denied":
			http.Error(w, "sensitive", http.StatusForbidden)
			return
		case "api-error":
			w.Header().Set("Content-Type", "application/xml")
			w.Write([]byte("<error>sensitive</error>"))
			return
		}
		// Do not trust a mislabeled original returned instead of the expected FLAC.
		w.Header().Set("Content-Type", "audio/flac")
		w.Write(raw)
	}))
	defer server.Close()
	dir := t.TempDir()
	lib, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(t.Context(), lib, nil)
	defer manager.Close()
	for _, id := range []string{"ok", "redirect", "denied", "api-error", "playback-only"} {
		method := "download"
		if id == "playback-only" {
			method = "stream"
		}
		job := Job{Track: music.Track{ID: music.ID("subsonic-test-" + id), Title: "Silent " + id}, Resolve: func(context.Context, music.Track, music.Quality) (music.StreamInfo, error) {
			return music.StreamInfo{URL: server.URL + "/rest/" + method + ".view?u=test&t=sensitive&s=salt&id=" + id, Codec: "flac", Bitrate: 800}, nil
		}}
		err = manager.download(t.Context(), job)
		if id != "ok" {
			if err == nil || strings.Contains(err.Error(), "sensitive") {
				t.Fatal("unexpected success or secret leaked", id)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	path, saved, err := reopened.Resolve("subsonic-test-ok")
	if err != nil || len(reopened.Tracks("")) != 1 || filepath.Ext(path) != ".mp3" || saved.Codec != "mp3" || saved.Bitrate != 0 {
		t.Fatal("wrong library", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("incomplete audio", err)
	}
	meta, err := os.ReadFile(filepath.Join(dir, "library.json"))
	if err != nil || bytes.Contains(meta, []byte("sensitive")) || bytes.Contains(meta, []byte("download.view")) {
		t.Fatal("metadata contains stream credentials", err)
	}
}
