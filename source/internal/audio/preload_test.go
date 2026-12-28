package audio

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestFadeVolumesRemainBoundedAndRespectMute(t *testing.T) {
	for _, v := range []float64{0, .5, 1} {
		for _, x := range []float64{-1, 0, .2, .5, 1, 2} {
			a, b := fadeVolumes(v, x)
			if a < 0 || b < 0 || math.Abs(a+b-v*v) > 1e-9 {
				t.Fatal("fade changes total gain", v, x, a, b)
			}
		}
	}
}

func TestReplacingPreloadCancelsOldResolver(t *testing.T) {
	p := New(t.TempDir(), nil)
	defer p.Close()
	entered, cancelled := make(chan struct{}), make(chan struct{})
	p.Preload("old", func(ctx context.Context) (string, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		return "", ctx.Err()
	}, "", "")
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("preload did not start")
	}
	p.Preload("new", func(context.Context) (string, error) { return "", errors.New("unavailable") }, "", "")
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("old preload retained")
	}
	p.Stop()
	terminalWait(t, p, func(s Snapshot) bool { return s.WarmKey == "" })
}

func TestRealPreloadedCrossfadePauseResumeAndCleanup(t *testing.T) {
	data := fixture(t)
	var requests, resolutions, misses atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); w.Write(data) }))
	defer server.Close()
	dir := t.TempDir()
	p := New(dir, nil)
	defer p.Close()
	p.Volume(0)
	p.Play(func(context.Context) (string, error) { return server.URL, nil })
	terminalWait(t, p, func(s Snapshot) bool { return s.Playing || s.Error != "" })
	if s := p.Snapshot(); s.Error != "" {
		t.Fatal(s.Error)
	}
	p.Preload("next", func(context.Context) (string, error) { resolutions.Add(1); return server.URL, nil }, "", "")
	terminalWait(t, p, func(s Snapshot) bool { return s.WarmKey == "next" })
	id := p.PlayQueuedAt("next", func(context.Context) (string, error) { misses.Add(1); return "", errors.New("cache miss") }, "", "", 0, false, 800*time.Millisecond)
	terminalWait(t, p, func(s Snapshot) bool { return s.ID == id && s.Playing && s.Position > .1 })
	p.Pause()
	terminalWait(t, p, func(s Snapshot) bool { return s.Paused })
	before := p.Snapshot().Position
	time.Sleep(250 * time.Millisecond)
	if p.Snapshot().Position != before {
		t.Fatal("paused crossfade advances position")
	}
	p.Resume()
	terminalWait(t, p, func(s Snapshot) bool { return s.Playing && s.Position > before+.8 })
	if resolutions.Load() != 1 || misses.Load() != 0 || requests.Load() != 2 {
		t.Fatal("preload resolved/downloaded more than once", resolutions.Load(), misses.Load(), requests.Load())
	}
	p.Seek(1)
	terminalWait(t, p, func(s Snapshot) bool { return !s.Loading && s.Playing && s.Position >= 1 && s.Position < 2 })
	p.Stop()
	terminalWait(t, p, func(s Snapshot) bool { return s.ID == 0 })
	files, err := filepath.Glob(filepath.Join(dir, "audio-*.part"))
	if err != nil || len(files) != 0 {
		t.Fatal("crossfade retained spools", files, err)
	}
}

type silenceReader struct{ bytes atomic.Int64 }

func (r *silenceReader) Read(p []byte) (int, error) {
	clear(p)
	r.bytes.Add(int64(len(p)))
	return len(p), nil
}

func TestRealRetireStopsOldPlayerAndClearsBufferedAudio(t *testing.T) {
	fixture(t)
	out, err := device()
	if err != nil {
		t.Fatal(err)
	}
	r := &silenceReader{}
	old := out.NewPlayer(r)
	old.SetVolume(0)
	old.SetBufferSize(Rate * 4 / 8)
	old.Play()
	time.Sleep(150 * time.Millisecond)
	retirePlayer(old)
	count := r.bytes.Load()
	time.Sleep(150 * time.Millisecond)
	if old.IsPlaying() || old.BufferedSize() != 0 || r.bytes.Load() != count {
		t.Fatal("retired player still reads/plays old audio")
	}
}
