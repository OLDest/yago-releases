package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

var errVoiceFiles = errors.New("offline voice files unavailable")

// startVoiceSearch listens once, on request, without sending audio off the PC.
func (u *UI) startVoiceSearch() {
	go func() {
		ctx, cancel := context.WithTimeout(u.ctx, 15*time.Second)
		defer cancel()
		exe, err := os.Executable()
		result := ":unavailable"
		if err == nil {
			result, err = offlineRussianVoice(ctx, filepath.Join(filepath.Dir(exe), "voice-ru"), recordVoicePCM)
		}
		if errors.Is(err, errVoiceFiles) {
			result = ":no-voice-files"
		} else if err != nil {
			result = ":unavailable"
		}
		select {
		case u.up.events <- func() { u.handleVoiceResult("voice:" + result) }:
		case <-u.ctx.Done():
		}
	}()
}

// offlineRussianVoice loads the optional local model, recognizes one PCM utterance and releases the model.
func offlineRussianVoice(ctx context.Context, dir string, capture func(context.Context) ([]int16, error)) (string, error) {
	modelPath := filepath.Join(dir, "model")
	dllPath := filepath.Join(dir, "bin", "libvosk.dll")
	for _, filename := range []string{dllPath, filepath.Join(modelPath, "am", "final.mdl")} {
		if _, err := os.Stat(filename); err != nil {
			return "", fmt.Errorf("%w: %s", errVoiceFiles, filepath.Base(filename))
		}
	}
	dll, err := windows.LoadLibraryEx(dllPath, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errVoiceFiles, err)
	}
	defer windows.FreeLibrary(dll)

	var openModel func(string) uintptr
	var closeModel, closeRecognizer func(uintptr)
	var openRecognizer func(uintptr, float32) uintptr
	var accept func(uintptr, *int16, int32) int32
	var finalResult func(uintptr) string
	var logLevel func(int32)
	for _, symbol := range []struct {
		name string
		fn   any
	}{
		{"vosk_model_new", &openModel},
		{"vosk_model_free", &closeModel},
		{"vosk_recognizer_new", &openRecognizer},
		{"vosk_recognizer_free", &closeRecognizer},
		{"vosk_recognizer_accept_waveform_s", &accept},
		{"vosk_recognizer_final_result", &finalResult},
		{"vosk_set_log_level", &logLevel},
	} {
		addr, err := windows.GetProcAddress(dll, symbol.name)
		if err != nil {
			return "", fmt.Errorf("%w: %s", errVoiceFiles, symbol.name)
		}
		purego.RegisterFunc(symbol.fn, addr)
	}
	logLevel(-1)
	model := openModel(modelPath)
	if model == 0 {
		return "", errVoiceFiles
	}
	defer closeModel(model)
	recognizer := openRecognizer(model, voiceSampleRate)
	if recognizer == 0 {
		return "", errors.New("could not start Vosk")
	}
	defer closeRecognizer(recognizer)
	pcm, err := capture(ctx)
	if err != nil || len(pcm) == 0 {
		return "", err
	}
	if accept(recognizer, &pcm[0], int32(len(pcm))) < 0 {
		return "", errors.New("Vosk rejected recorded audio")
	}
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(finalResult(recognizer)), &result); err != nil {
		return "", err
	}
	return result.Text, nil
}
