package main

import (
	"runtime"
	"strings"

	"gioui.org/layout"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

var microphoneIcon = feedbackIcon(icons.AVMic)

// voiceSearchButton exposes push-to-talk beside the ordinary search button.
func (u *UI) voiceSearchButton(gtx layout.Context) layout.Dimensions {
	if runtime.GOOS != "windows" && runtime.GOOS != "android" {
		return layout.Dimensions{}
	}
	return layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return u.iconControl(gtx, &u.shell.voice, microphoneIcon, "Голосовой поиск и управление", u.shell.listening)
	})
}

// updateVoiceSearch starts one recognition request at a time.
func (u *UI) updateVoiceSearch(gtx layout.Context) {
	for u.shell.voice.Clicked(gtx) {
		if !u.shell.listening {
			u.shell.listening = true
			u.status = "Слушаю…"
			u.startVoiceSearch()
		}
	}
}

// voiceAction recognizes whole playback commands and keeps other phrases as search text.
func voiceAction(text string) (command, query string) {
	text = strings.TrimSpace(text)
	spoken := strings.ToLower(strings.TrimRight(text, ".!?"))
	switch spoken {
	case "пауза", "поставь на паузу", "поставь музыку на паузу", "pause":
		return "pause", ""
	case "продолжи", "продолжить", "возобнови", "resume", "play":
		return "resume", ""
	case "следующий", "следующий трек", "next", "next track":
		return "next", ""
	case "предыдущий", "предыдущий трек", "previous", "previous track":
		return "previous", ""
	case "стоп", "останови", "останови музыку", "stop":
		return "stop", ""
	}
	verb, rest, _ := strings.Cut(text, " ")
	switch strings.ToLower(verb) {
	case "найди", "поиск", "search":
		text = strings.TrimSpace(rest)
	}
	return "", text
}

// handleVoiceResult applies a recognition result on the same controller as typed search.
func (u *UI) handleVoiceResult(message string) bool {
	result, ok := strings.CutPrefix(message, "voice:")
	if !ok {
		return false
	}
	if !u.shell.listening {
		return true
	}
	u.shell.listening = false
	u.status = ""
	command, text := voiceAction(result)
	switch result {
	case "":
		u.status = "Речь не распознана"
	case ":cancel":
	case ":no-voice-files":
		u.status = "Не найдена офлайн-модель русского языка. Проверьте папку voice-ru рядом с YaGo"
	case ":unavailable":
		u.status = "Распознавание речи недоступно. Проверьте микрофон и язык речи"
	default:
		if command != "" {
			u.mediaCommand(command)
		} else if text != "" {
			u.editor.SetText(text)
			u.shell.tab = "search"
			u.load("search")
		}
	}
	return true
}
