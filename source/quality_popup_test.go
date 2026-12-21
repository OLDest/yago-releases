package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"yago/internal/music"
)

// TestQualityPopupRightEdgeIsReachable checks the menu's full width remains tappable on narrow and high-DPI phones.
func TestQualityPopupRightEdgeIsReachable(t *testing.T) {
	for _, tc := range []struct {
		screen image.Point
		scale  float32
		roomDP int
	}{
		{image.Pt(320, 640), 1, 220},
		{image.Pt(1080, 2460), 2.75, 280},
		{image.Pt(1080, 2460), 3, 220},
		{image.Pt(480, 320), 1.5, 140},
	} {
		u := &UI{theme: newUITheme(), quality: music.High, qualityMenuOpen: true}
		var router input.Router
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: tc.scale, PxPerSp: tc.scale}}
		room := gtx.Dp(unit.Dp(tc.roomDP))
		width := min(gtx.Dp(190), room)
		anchor := image.Pt(gtx.Dp(24), tc.screen.Y-gtx.Dp(48))
		// Measure real button heights so wrapping and font scale affect the tap location.
		measure := gtx
		var measurement op.Ops
		measure.Ops = &measurement
		measure.Constraints = layout.Constraints{Min: image.Pt(width-gtx.Dp(12), 0), Max: image.Pt(width-gtx.Dp(12), gtx.Dp(240))}
		var buttons [3]widget.Clickable
		labels := []string{u.basicQualityLabel(), "HQ · лучший MP3", "FLAC · без потерь"}
		var heights [3]int
		height := gtx.Dp(12) + 2*gtx.Dp(4)
		for i, label := range labels {
			heights[i] = u.button(measure, &buttons[i], label, i == 1).Size.Y
			height += heights[i]
		}
		frame := func() {
			ops.Reset()
			offset := op.Offset(anchor).Push(&ops)
			gtx.Constraints = layout.Constraints{Max: image.Pt(room, tc.screen.Y)}
			u.qualityButton(gtx)
			offset.Pop()
			router.Frame(&ops)
		}
		frame()
		point := anchor.Add(image.Pt(width-gtx.Dp(16), -height+heights[0]/2))
		if !point.In(image.Rectangle{Max: tc.screen}) {
			t.Fatal("test tap is outside the screen", tc, point)
		}
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Buttons: pointer.ButtonPrimary, Position: f32.Pt(float32(point.X), float32(point.Y))})
		frame()
		router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(float32(point.X), float32(point.Y))})
		if !u.qualityBasic.Clicked(gtx) {
			t.Fatal("quality option is not reachable at the popup's right edge", tc)
		}
	}
}
