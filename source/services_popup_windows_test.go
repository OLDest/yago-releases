package main

import (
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
)

// TestPhoneSourcesPageFitsScreen checks full-width source cards at phone sizes and DPI without clipped edges or extra fonts.
func TestPhoneSourcesPageFitsScreen(t *testing.T) {
	for _, c := range []struct {
		size  image.Point
		scale float32
	}{{image.Pt(320, 640), 1}, {image.Pt(380, 820), 1}, {image.Pt(576, 1280), 1.5}} {
		u := serviceTestUI(t)
		u.services.mode = "all"
		u.applyServiceMode(false)
		u.openSourcesMenu()
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: c.scale, PxPerSp: c.scale}, Constraints: layout.Exact(c.size)}
		paint.Fill(&ops, bg)
		u.layout(gtx)
		w, e := headless.NewWindow(c.size.X, c.size.Y)
		if e != nil {
			t.Fatal(e)
		}
		if e = w.Frame(&ops); e != nil {
			w.Release()
			t.Fatal(e)
		}
		im := image.NewRGBA(image.Rectangle{Max: c.size})
		e = w.Screenshot(im)
		w.Release()
		if e != nil {
			t.Fatal(e)
		}
		bounds := image.Rectangle{}
		for y := 0; y < c.size.Y; y++ {
			for x := 0; x < c.size.X; x++ {
				p := im.RGBAAt(x, y)
				// Include antialiased yellow card edges without counting neutral text as menu geometry.
				if int(p.R)-int(p.B) > 40 && int(p.G)-int(p.B) > 40 && p.R > 100 && p.A == 255 {
					r := image.Rect(x, y, x+1, y+1)
					if bounds.Empty() {
						bounds = r
					} else {
						bounds = bounds.Union(r)
					}
				}
			}
		}
		if bounds.Empty() || bounds.Min.X < gtx.Dp(8) || bounds.Max.X > c.size.X-gtx.Dp(8) || bounds.Min.Y < gtx.Dp(8) || bounds.Max.Y > c.size.Y-gtx.Dp(8) || bounds.Dx() < c.size.X-gtx.Dp(32) || u.fit.menuSize < len(u.disc.entries) {
			t.Fatalf("source page clipped or missing cards: viewport=%v scale=%v bounds=%v capacity=%d", c.size, c.scale, bounds, u.fit.menuSize)
		}
		if u.systemFonts {
			t.Fatal("source page loaded extra fonts")
		}
		if out := os.Getenv("YAGO_POPUP_RENDER_DIR"); out != "" {
			if e = os.MkdirAll(out, 0700); e != nil {
				t.Fatal(e)
			}
			f, e := os.Create(filepath.Join(out, fmt.Sprintf("profiles-%dx%d.png", c.size.X, c.size.Y)))
			if e != nil {
				t.Fatal(e)
			}
			e = png.Encode(f, im)
			f.Close()
			if e != nil {
				t.Fatal(e)
			}
		}
	}
}
