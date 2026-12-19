package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type offlineBudgetUI struct {
	totalMB         int64
	slider          widget.Float
	editor          widget.Editor
	save, unlimited widget.Clickable
	list            widget.List
	error           string
}

// openOfflineBudget loads a draft without changing or deleting any saved downloads.
func (u *UI) openOfflineBudget() {
	if u.off.library == nil {
		return
	}
	b := &u.off.budget
	total, err := storageCapacity(filepath.Join(stateDir, "offline"))
	b.totalMB = total >> 20
	b.error = ""
	if err != nil || b.totalMB <= 0 {
		b.totalMB = 0
		b.error = "Не удалось определить объём памяти. Введите лимит в МБ вручную."
	}
	b.editor.SingleLine, b.editor.Submit = true, true
	b.editor.InputHint = key.HintNumeric
	b.editor.Filter = "0123456789"
	b.editor.SetText(strconv.FormatInt(max(256, u.off.library.Limit()>>20), 10))
	if b.totalMB > 0 {
		b.slider.Value = float32(min(b.totalMB, max(256, u.off.library.Limit()>>20))) / float32(b.totalMB)
	}
	b.list.Axis = layout.Vertical
	u.status = "При превышении лимита удаляются давно не слушавшиеся загрузки"
	u.showMenu("offline-budget", nil)
}

// budgetSliderMB quantizes the selected capacity to the slider's screen-dependent touch steps.
func budgetSliderMB(value float32, totalMB int64, width, touchStep int) int64 {
	steps := max(1, width/max(1, touchStep))
	fraction := math.Round(float64(value)*float64(steps)) / float64(steps)
	return min(totalMB, max(min(int64(256), totalMB), int64(math.Round(fraction*float64(totalMB)))))
}

// offlineBudgetPanel synchronizes percentage and manual MB input, persisting only an explicit save.
func (u *UI) offlineBudgetPanel(gtx layout.Context) layout.Dimensions {
	b := &u.off.budget
	for {
		_, ok := b.editor.Update(gtx)
		if !ok {
			break
		}
		if mb, err := strconv.ParseInt(strings.TrimSpace(b.editor.Text()), 10, 64); err == nil && b.totalMB > 0 {
			b.slider.Value = float32(min(b.totalMB, max(int64(0), mb))) / float32(b.totalMB)
		}
	}
	if b.slider.Update(gtx) && b.totalMB > 0 {
		mb := budgetSliderMB(b.slider.Value, b.totalMB, gtx.Constraints.Max.X, gtx.Dp(4))
		b.slider.Value = float32(mb) / float32(b.totalMB)
		b.editor.SetText(strconv.FormatInt(mb, 10))
		b.error = ""
	}
	for b.save.Clicked(gtx) {
		mb, err := strconv.ParseInt(strings.TrimSpace(b.editor.Text()), 10, 64)
		if err != nil || mb < 256 || mb > math.MaxInt64>>20 || (b.totalMB > 0 && mb > b.totalMB) {
			b.error = "Введите целое число от 256 МБ до общего объёма памяти"
			continue
		}
		u.offlineOptionAction(menuEntry{Action: fmt.Sprintf("offline-limit:%d", mb<<20)})
	}
	for b.unlimited.Clicked(gtx) {
		u.offlineOptionAction(menuEntry{Action: "offline-limit:0"})
	}
	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return u.label(gtx, "Лимит загруженной музыки", 20, white)
		},
		func(gtx layout.Context) layout.Dimensions {
			text := "Объём памяти недоступен"
			if b.totalMB > 0 {
				mb, _ := strconv.ParseInt(b.editor.Text(), 10, 64)
				text = fmt.Sprintf("%.1f%% · %s МБ из %d МБ", 100*float64(mb)/float64(b.totalMB), b.editor.Text(), b.totalMB)
			}
			return u.label(gtx, text, 14, white)
		},
		func(gtx layout.Context) layout.Dimensions {
			if b.totalMB == 0 {
				gtx = gtx.Disabled()
			}
			return material.Slider(u.theme, &b.slider).Layout(gtx)
		},
		func(gtx layout.Context) layout.Dimensions {
			return material.Editor(u.theme, &b.editor, "Лимит в МБ").Layout(gtx)
		},
		func(gtx layout.Context) layout.Dimensions { return u.label(gtx, b.error, 12, muted) },
		func(gtx layout.Context) layout.Dimensions { return u.button(gtx, &b.save, "Сохранить", true) },
		func(gtx layout.Context) layout.Dimensions {
			return u.button(gtx, &b.unlimited, "Без ограничения", false)
		},
	}
	return b.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions { return inset(8, rows[i])(gtx) })
}
