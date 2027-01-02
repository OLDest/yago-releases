package main

import "yago/internal/mobile"

// startVoiceSearch asks the current Android activity to open the system recognizer.
func (u *UI) startVoiceSearch() {
	if _, err := mobile.Call("startVoiceSearch", ""); err != nil {
		u.handleVoiceResult("voice::unavailable")
	}
}
