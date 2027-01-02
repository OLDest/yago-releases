package main

import (
	"gioui.org/layout"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
	"image"
	"strings"
	"yago/internal/music"
)

type trackFeedbackUI struct {
	blocks []widget.Clickable
	liked  map[music.ID]bool
}

var rowLikeIcon = feedbackIcon(icons.ActionFavoriteBorder)
var rowLikedIcon = feedbackIcon(icons.ActionFavorite)

func feedbackIcon(data []byte) *widget.Icon {
	icon, err := widget.NewIcon(data)
	if err != nil {
		panic(err)
	}
	return icon
}

func supportsFeedback(id music.ID) bool {
	return !music.IsLocal(id)
}

func (u *UI) trackLiked(t music.Track) bool {
	if liked, known := u.trackFeedback.liked[t.ID]; known {
		return liked
	}
	if (music.IsMTS(t.ID) || music.IsSubsonic(t.ID)) && t.Starred {
		return true
	}
	if !u.isOfflineView() && u.disc.view.Kind == "likes" {
		for _, visible := range u.tracks {
			if visible.ID == t.ID {
				return true
			}
		}
	}
	return false
}

// Bind feedback to the track shown by Android, not whatever starts before the
// queued callback reaches the UI. No network work runs on the service thread.
func (u *UI) notificationFeedback(command string) bool {
	action, id, _ := strings.Cut(command, ":")
	if action != "like" && action != "dislike" {
		return false
	}
	if id == "" || music.ID(id) != u.current.ID || u.api == nil || !supportsFeedback(u.current.ID) {
		return true
	}
	if action == "like" {
		u.likeTrack(u.current)
	} else {
		u.moderateTrack(menuEntry{Action: "dislike", ID: u.current.ID}, u.current)
	}
	return true
}

func (u *UI) markTrackLiked(id music.ID, liked bool) {
	if u.trackFeedback.liked == nil {
		u.trackFeedback.liked = make(map[music.ID]bool)
	}
	u.trackFeedback.liked[id] = liked
}

func (u *UI) likeTrack(t music.Track) {
	if t.ID == "" {
		return
	}
	if u.blocked(t) {
		u.status = "Сначала снимите блокировку трека или исполнителя"
		return
	}
	action := "like"
	if u.trackLiked(t) {
		action = "unlike"
	}
	u.moderateTrack(menuEntry{Action: action, ID: t.ID}, t)
}

// trackFeedbackInputs opens song actions without playing or blocking the row.
func (u *UI) trackFeedbackInputs(gtx layout.Context) {
	if u.page == "playlists" || u.disc.menu != "" {
		return
	}
	for i := range u.trackFeedback.blocks {
		if i >= len(u.tracks) {
			break
		}
		if u.trackFeedback.blocks[i].Clicked(gtx) {
			u.qualityMenuOpen = false
			u.trackMenu(u.tracks[i], true, i)
			return
		}
	}
}

// These controls are siblings of the playback hit area, never its children.
func (u *UI) trackRowActions(gtx layout.Context, i int) layout.Dimensions {
	if u.page == "playlists" || i >= len(u.tracks) || i >= len(u.trackFeedback.blocks) {
		return layout.Dimensions{}
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.offlineRowAction(gtx, i)
		}), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := u.iconControl(gtx, &u.trackFeedback.blocks[i], moreIcon, "Действия с треком", false)
			if u.shell.rowMenu && u.disc.menu == "actions" && u.shell.actionTrack.ID == u.tracks[i].ID &&
				(u.editableServerPlaylist() == nil || u.disc.remote.row == i) {
				rowHeight, right := gtx.Dp(62), gtx.Dp(26)
				if u.page == "discovery" {
					rowHeight, right = gtx.Dp(64), gtx.Dp(12)
				}
				x := u.fit.viewport.X - right - d.Size.X
				y := u.shell.contentTop + (i-u.fit.offset)*rowHeight + (rowHeight-d.Size.Y)/2
				u.shell.rowAnchor = image.Rectangle{Min: image.Pt(x, y), Max: image.Pt(x+d.Size.X, y+d.Size.Y)}
			}
			return d
		}))
}
