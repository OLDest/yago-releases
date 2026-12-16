//go:build !windows

package main

import (
	"log"
	"runtime"

	gioevent "gioui.org/io/event"
	"yago/internal/mobile"
	"yago/internal/nowplaying"
)

func (u *UI) initPlatform() {
	if runtime.GOOS != "darwin" {
		return
	}
	go func() {
		if err := nowplaying.Start(u.ctx, func(command string) {
			select {
			case mobile.Commands <- command:
			case <-u.ctx.Done():
			}
		}); err != nil {
			log.Print("now playing: " + err.Error())
		}
	}()
}
func (u *UI) platformEvent(e gioevent.Event) {}
