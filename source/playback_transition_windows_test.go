package main

import (
	"context"
	"fmt"
	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
	"yago/internal/audio"
	"yago/internal/music"
)

func TestMusifyPreloadKeyUsesStableProvider(t *testing.T) {
	u := &UI{}
	u.services.enabled = true
	u.services.musify = &music.Musify{}
	track := music.Track{ID: "musify-123"}
	first := u.audioKey(track)
	if first != u.audioKey(track) {
		t.Fatal("new API wrappers invalidated the same Musify preload")
	}
	u.services.musify = &music.Musify{}
	if first == u.audioKey(track) {
		t.Fatal("changed Musify provider reused a stale preload")
	}
}

func TestTransitionControlsRender(t *testing.T) {
	out := os.Getenv("YAGO_TRANSITION_RENDER_DIR")
	if out == "" {
		t.Skip("opt-in rendered seek control review")
	}
	u := &UI{theme: newUITheme(), player: audio.New(t.TempDir(), nil), current: music.Track{ID: "test", Title: "Навигация по треку", Artists: []music.Named{{Name: "YaGo"}}, DurationMS: 180000}, volume: .65, pauseRequested: true}
	defer u.player.Close()
	u.playID = u.player.PlayAt(func(ctx context.Context) (string, error) { <-ctx.Done(); return "", ctx.Err() }, 60, true)
	until := time.Now().Add(time.Second)
	for u.player.Snapshot().ID != u.playID && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	u.theme.Palette.Bg = bg
	u.theme.Palette.Fg = white
	u.theme.Palette.ContrastBg = accent
	u.theme.Palette.ContrastFg = bg
	if err := os.MkdirAll(out, 0700); err != nil {
		t.Fatal(err)
	}
	for _, size := range []image.Point{image.Pt(1080, 160), image.Pt(800, 180), image.Pt(380, 240), image.Pt(320, 240)} {
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size)}
		paint.Fill(&ops, bg)
		var d layout.Dimensions
		if size.X >= 900 {
			d = u.playerBar(gtx)
		} else if size.X >= 600 {
			d = u.compactPlayer(gtx)
		} else {
			d = u.phonePlayer(gtx)
		}
		if d.Size.X > size.X || d.Size.Y > size.Y {
			t.Fatal("controls overflow", size, d.Size)
		}
		w, err := headless.NewWindow(size.X, size.Y)
		if err != nil {
			t.Fatal(err)
		}
		if err = w.Frame(&ops); err != nil {
			w.Release()
			t.Fatal(err)
		}
		im := image.NewRGBA(image.Rectangle{Max: size})
		err = w.Screenshot(im)
		w.Release()
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(out, fmt.Sprintf("%dx%d.png", size.X, size.Y)))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, im)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
