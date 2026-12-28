package main

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"yago/internal/offline"
)

// TestBudgetSliderUsesScreenSteps checks bounds and finer selection on wider screens.
func TestBudgetSliderUsesScreenSteps(t *testing.T) {
	const total = int64(65536)
	for _, width := range []int{160, 320, 1080} {
		if got := budgetSliderMB(0, total, width, 4); got != 256 {
			t.Fatal("minimum", width, got)
		}
		if got := budgetSliderMB(1, total, width, 4); got != total {
			t.Fatal("maximum", width, got)
		}
	}
	narrow := budgetSliderMB(0.333, total, 160, 4)
	wide := budgetSliderMB(0.333, total, 1080, 4)
	if narrow == wide || wide < 256 || wide > total {
		t.Fatal("slider steps do not adapt to width", narrow, wide)
	}
}

// TestBudgetManualValidationAndPersistence checks invalid values cannot change the budget and exact MB survive reopening.
func TestBudgetManualValidationAndPersistence(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := filepath.Join(t.TempDir(), "offline")
	library, err := offline.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	u := &UI{ctx: ctx, events: make(chan event, 8), theme: newUITheme()}
	u.off.library = library
	u.off.budget.totalMB = 65536
	u.off.budget.list.Axis = layout.Vertical
	u.off.budget.editor.SingleLine = true
	frame := func() {
		var ops op.Ops
		u.offlineBudgetPanel(layout.Context{Ops: &ops, Metric: unit.Metric{PxPerDp: 2.75, PxPerSp: 2.75}, Constraints: layout.Exact(image.Pt(1080, 2460))})
	}
	for _, bad := range []string{"", "0", "255", "65537", "-1", "1.5", "word", "9223372036854775807"} {
		u.showMenu("offline-budget", nil)
		u.off.budget.editor.SetText(bad)
		u.off.budget.save.Click()
		frame()
		if u.off.budget.error == "" || library.Limit() != 0 || u.disc.menu != "offline-budget" {
			t.Fatal("invalid MB changed the limit", bad)
		}
	}
	for _, mb := range []int64{256, 12345, 32768, 65536} {
		u.showMenu("offline-budget", nil)
		u.off.budget.editor.SetText(fmt.Sprint(mb))
		u.off.budget.save.Click()
		frame()
		select {
		case e := <-u.events:
			if e.kind != "offline-budgeted" || e.err != nil {
				t.Fatal(e)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("save did not finish")
		}
		reopened, err := offline.Open(dir)
		if err != nil || reopened.Limit() != mb<<20 {
			t.Fatal("manual MB did not persist exactly", mb, err)
		}
	}
	u.off.budget.unlimited.Click()
	frame()
	select {
	case e := <-u.events:
		if e.err != nil || library.Limit() != 0 {
			t.Fatal("unlimited setting failed", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("unlimited save did not finish")
	}
}
