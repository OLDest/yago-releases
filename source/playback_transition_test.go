package main

import (
	"context"
	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"image"
	"math"
	"sync/atomic"
	"testing"
	"time"
	"yago/internal/audio"
	"yago/internal/music"
)

type preloadProbe struct {
	music.Backend
	calls  atomic.Int32
	target chan music.ID
}

func (p *preloadProbe) Stream(ctx context.Context, t music.Track, q music.Quality) (music.StreamInfo, error) {
	p.calls.Add(1)
	p.target <- t.ID
	<-ctx.Done()
	return music.StreamInfo{}, ctx.Err()
}

// TestPrepareNextStartsImmediatelyAndUsesShuffleOrderOnce verifies early one-track preloading.
func TestPrepareNextStartsImmediatelyAndUsesShuffleOrderOnce(t *testing.T) {
	probe := &preloadProbe{target: make(chan music.ID, 4)}
	p := audio.New(t.TempDir(), nil)
	defer p.Close()
	u := &UI{api: &music.API{Backend: probe}, player: p, playID: 7, quality: music.High, index: 0, queue: []music.Track{{ID: "current", DurationMS: 120000}, {ID: "wrong"}, {ID: "next"}}, order: []int{0, 2, 1}, orderPos: 0}
	u.current = u.queue[0]
	u.prepareNext(audio.Snapshot{ID: 7, Paused: true})
	u.prepareNext(audio.Snapshot{ID: 6, Playing: true})
	if probe.calls.Load() != 0 {
		t.Fatal("preload started while paused or for a stale playback")
	}
	for i := 0; i < 20; i++ {
		u.prepareNext(audio.Snapshot{ID: 7, Playing: true, Position: 0})
	}
	select {
	case id := <-probe.target:
		if id != "next" {
			t.Fatal("wrong shuffle target", id)
		}
	case <-time.After(time.Second):
		t.Fatal("preload not started")
	}
	if probe.calls.Load() != 1 {
		t.Fatal("duplicate preload")
	}
	u.quality = music.Normal
	u.prepareNext(audio.Snapshot{ID: 7, Playing: true, Position: 1})
	select {
	case <-probe.target:
	case <-time.After(time.Second):
		t.Fatal("quality change kept old preload")
	}
}

func TestRealUIAutoCrossfadeUsesWarmTrack(t *testing.T) {
	withPlaybackDemo(t)
	url, requests := playbackFixture(t)
	demoURL = url
	u := demoPlaybackUI(t)
	u.queue = []music.Track{{ID: "one", DurationMS: 4000}, {ID: "two", DurationMS: 4000}}
	u.resetOrder(0)
	u.start(0)
	until := time.Now().Add(8 * time.Second)
	for time.Now().Before(until) {
		u.checkAdvance()
		s := u.player.Snapshot()
		if s.Error != "" {
			t.Fatal(s.Error)
		}
		if u.index == 1 && s.ID == u.playID && s.Playing && s.Position > .2 {
			if requests.Load() != 2 {
				t.Fatal("next track was requested twice", requests.Load())
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("natural transition failed", u.index, u.player.Snapshot())
}

func TestSeekPositionBounds(t *testing.T) {
	for _, c := range []struct {
		v              float32
		duration, want float64
	}{{.5, 120, 60}, {-1, 120, 0}, {2, 120, 119.75}, {1, 0, 0}, {float32(math.NaN()), 120, 0}} {
		if got := seekPosition(c.v, c.duration); got != c.want {
			t.Fatal(got, c)
		}
	}
}

func TestSeekSliderMouseAndTouchPreservePausedState(t *testing.T) {
	for _, source := range []pointer.Source{pointer.Mouse, pointer.Touch} {
		t.Run(map[pointer.Source]string{pointer.Mouse: "mouse", pointer.Touch: "touch"}[source], func(t *testing.T) {
			p := audio.New(t.TempDir(), nil)
			defer p.Close()
			id := p.PlayAt(func(ctx context.Context) (string, error) { <-ctx.Done(); return "", ctx.Err() }, 0, true)
			until := time.Now().Add(time.Second)
			for p.Snapshot().ID != id && time.Now().Before(until) {
				time.Sleep(time.Millisecond)
			}
			u := &UI{theme: newUITheme(), player: p, playID: id, current: music.Track{ID: "one", DurationMS: 120000}, pauseRequested: true}
			var router input.Router
			var ops op.Ops
			gtx := layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(400, 24))}
			u.seekBar(gtx)
			router.Frame(&ops)
			router.Queue(pointer.Event{Kind: pointer.Press, Source: source, Buttons: pointer.ButtonPrimary, Position: f32.Pt(200, 12)}, pointer.Event{Kind: pointer.Release, Source: source, Position: f32.Pt(200, 12)})
			ops.Reset()
			u.seekBar(gtx)
			if math.Abs(u.requestedOffset-60) > 1 || !u.pauseRequested {
				t.Fatal("slider did not seek at center, or resumed playback", u.requestedOffset)
			}
		})
	}
}
