//go:build !windows && !android

package main

// startVoiceSearch leaves speech recognition unavailable on other targets.
func (u *UI) startVoiceSearch() {}
