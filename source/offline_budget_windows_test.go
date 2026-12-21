package main

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"yago/internal/audio"
)

// TestBudget1080LayoutAndKeyboardSpace renders the actual settings page at phone DPI, including reduced keyboard space.
func TestBudget1080LayoutAndKeyboardSpace(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		scale         float32
	}{{1080, 2460, 2.75}, {1080, 2460, 3}, {1080, 1450, 2.75}, {1080, 740, 1}} {
		ctx, cancel := context.WithCancel(context.Background())
		u := &UI{ctx: ctx, theme: newUITheme(), player: audio.New(t.TempDir(), nil)}
		u.off.budget.totalMB = 107211
		u.off.budget.slider.Value = 12345.0 / 107211
		u.off.budget.editor.SingleLine = true
		u.off.budget.editor.SetText("12345")
		u.off.budget.list.Axis = layout.Vertical
		u.showMenu("offline-budget", nil)
		var ops op.Ops
		var router input.Router
		gtx := layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: tc.scale, PxPerSp: tc.scale}, Constraints: layout.Exact(image.Pt(tc.width, tc.height))}
		paint.Fill(&ops, bg)
		d := u.layout(gtx)
		if d.Size.X > tc.width || d.Size.Y > tc.height {
			t.Fatal("budget page exceeds viewport", tc, d.Size)
		}
		w, err := headless.NewWindow(tc.width, tc.height)
		if err != nil {
			t.Fatal(err)
		}
		err = w.Frame(&ops)
		im := image.NewRGBA(image.Rect(0, 0, tc.width, tc.height))
		if err == nil {
			err = w.Screenshot(im)
		}
		w.Release()
		u.player.Close()
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		// The save button spans almost the full width. A clipped control cannot satisfy both margins.
		fullRows := 0
		for y := 0; y < tc.height; y++ {
			left, right := im.RGBAAt(int(24*tc.scale), y), im.RGBAAt(tc.width-int(24*tc.scale), y)
			if int(left.R)-int(left.B) > 80 && int(right.R)-int(right.B) > 80 && left.G > 120 && right.G > 120 {
				fullRows++
			}
		}
		if dir := os.Getenv("YAGO_BUDGET_RENDER_DIR"); dir != "" {
			if err = os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("budget-%dx%d-%.2f.png", tc.width, tc.height, tc.scale)))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, im)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		if fullRows < int(10*tc.scale) {
			t.Fatal("save button not fully visible", tc, fullRows)
		}
	}
}
