package main

import (
	"fmt"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"
	"image"
	"image/color"
)

// trackActionsButton anchors only the current-player menu, not a row-specific menu.
func (u *UI) trackActionsButton(gtx layout.Context) layout.Dimensions {
	d := u.iconControl(gtx, &u.disc.actions, moreIcon, "Действия и качество", u.disc.menu == "actions" && !u.shell.rowMenu)
	if u.disc.menu != "actions" || u.shell.rowMenu {
		return d
	}
	return u.menuDropdown(gtx, d, false)
}

// menuDropdown shows track actions in one bounded popup, scrolling only when needed.
func (u *UI) menuDropdown(gtx layout.Context, d layout.Dimensions, below bool) layout.Dimensions {
	width := min(gtx.Dp(320), u.fit.viewport.X-gtx.Dp(16))
	if (u.disc.menu == "services" || u.disc.menu == "accounts") && u.fit.viewport.X < gtx.Dp(900) {
		// This anchor sits before the update button, not at the screen edge.
		// A full 320dp popup extends past the left edge on narrow phones.
		width = min(gtx.Dp(220), u.fit.viewport.X*2/5)
	}
	height := max(gtx.Dp(100), u.fit.viewport.Y-gtx.Dp(120))
	rowPopup := u.disc.menu == "actions" && u.shell.rowMenu
	if rowPopup {
		room := max(u.shell.rowAnchor.Min.Y-gtx.Dp(12), u.fit.viewport.Y-u.shell.rowAnchor.Max.Y-gtx.Dp(12))
		height = min(height, max(gtx.Dp(100), room))
	}

	row, padding, pager := gtx.Dp(40), gtx.Dp(12), gtx.Dp(36)
	size := max(1, (height-padding)/row)
	trackActions := u.disc.menu == "actions"
	if !trackActions && size < len(u.disc.entries) {
		size = max(1, (height-padding-pager)/row)
	}
	if trackActions {
		size = max(1, len(u.disc.entries))
		u.fit.menuPage = 0
	}
	pages := max(1, (len(u.disc.entries)+size-1)/size)
	u.fit.menuPage = min(u.fit.menuPage, pages-1)
	u.fit.menuSize = size
	start, end := u.fit.menuPage*size, min(len(u.disc.entries), (u.fit.menuPage+1)*size)
	popupHeight := (end-start)*row + padding
	if trackActions {
		popupHeight = min(popupHeight, height)
	}
	if pages > 1 {
		popupHeight += pager
	}

	macro := op.Record(gtx.Ops)
	shield := gtx
	shield.Constraints = layout.Exact(image.Pt(20000, 20000))
	offset := op.Offset(image.Pt(-10000, -10000)).Push(gtx.Ops)
	paint.FillShape(gtx.Ops, color.NRGBA{A: 105}, clip.Rect{Max: shield.Constraints.Min}.Op())
	u.disc.dismiss.Layout(shield, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Min} })
	offset.Pop()
	x := 0
	if u.disc.menu != "waves" {
		x = d.Size.X - width
	}
	y := -popupHeight - gtx.Dp(6)
	if below {
		y = d.Size.Y + gtx.Dp(6)
	}
	if rowPopup {
		x = max(gtx.Dp(8), min(u.shell.rowAnchor.Max.X-width, u.fit.viewport.X-width-gtx.Dp(8)))
		y = u.shell.rowAnchor.Max.Y + gtx.Dp(6)
		if y+popupHeight > u.fit.viewport.Y-gtx.Dp(8) {
			y = u.shell.rowAnchor.Min.Y - popupHeight - gtx.Dp(6)
		}
		y = max(gtx.Dp(8), min(y, u.fit.viewport.Y-popupHeight-gtx.Dp(8)))
	}
	position := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	radius, edge, shadow := gtx.Dp(10), gtx.Dp(1), gtx.Dp(3)
	paint.FillShape(gtx.Ops, color.NRGBA{A: 150}, clip.UniformRRect(image.Rect(-shadow, -shadow, width+shadow, popupHeight+shadow*2), radius+shadow).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, accent, clip.UniformRRect(image.Rect(0, 0, width, popupHeight), radius).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, color.NRGBA{R: 37, G: 42, B: 52, A: 255}, clip.UniformRRect(image.Rect(edge, edge, width-edge, popupHeight-edge), radius-edge).Op(gtx.Ops))
	// Track actions share one scroll surface; selector menus retain their existing pagination.
	entry := func(gtx layout.Context, i int) layout.Dimensions {
		cell := gtx
		cell.Constraints = layout.Exact(image.Pt(width-padding, row))
		if u.disc.entries[i].Selected {
			paint.FillShape(gtx.Ops, accent, clip.UniformRRect(image.Rect(0, 0, width-padding, row), gtx.Dp(6)).Op(gtx.Ops))
		}
		return u.disc.clicks[i].Layout(cell, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 5, Bottom: 5, Left: 7, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Label(u.textTheme(u.disc.entries[i].Label), 12, u.disc.entries[i].Label)
				if u.disc.entries[i].Selected {
					l.Color = bg
				}
				l.MaxLines = 2
				return l.Layout(gtx)
			})
		})
	}
	if trackActions {
		at := op.Offset(image.Pt(gtx.Dp(6), gtx.Dp(6))).Push(gtx.Ops)
		list := gtx
		list.Constraints = layout.Exact(image.Pt(width-padding, popupHeight-padding))
		u.disc.popupList.Layout(list, len(u.disc.entries), entry)
		at.Pop()
	} else {
		for i := start; i < end; i++ {
			at := op.Offset(image.Pt(gtx.Dp(6), gtx.Dp(6)+(i-start)*row)).Push(gtx.Ops)
			entry(gtx, i)
			at.Pop()
		}
	}

	if pages > 1 {
		at := op.Offset(image.Pt(gtx.Dp(6), popupHeight-pager-gtx.Dp(6))).Push(gtx.Ops)
		p := gtx
		p.Constraints = layout.Exact(image.Pt(width-padding, pager))
		layout.Flex{Alignment: layout.Middle}.Layout(p, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if u.fit.menuPage == 0 {
				return layout.Dimensions{}
			}
			return u.fitButton(gtx, &u.fit.menuPrevious, "<", false)
		}), layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return u.label(gtx, fmt.Sprintf("%d / %d", u.fit.menuPage+1, pages), 11, muted)
			})
		}), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if u.fit.menuPage+1 == pages {
				return layout.Dimensions{}
			}
			return u.fitButton(gtx, &u.fit.menuNext, ">", false)
		}))
		at.Pop()
	}
	position.Pop()
	op.Defer(gtx.Ops, macro.Stop())
	return d
}
