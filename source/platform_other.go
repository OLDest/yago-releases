//go:build !windows

package main

import gioevent "gioui.org/io/event"

type platformSettings struct{}

func (u *UI) volumeKeyMenu(items []menuEntry) []menuEntry { return items }
func (u *UI) toggleVolumeKeys()                           {}

func (u *UI) initPlatform()                  {}
func (u *UI) platformEvent(e gioevent.Event) {}
