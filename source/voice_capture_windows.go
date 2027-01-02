package main

import (
	"context"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const voiceSampleRate = 16000

var voiceWinMM = windows.NewLazySystemDLL("winmm.dll")

type voiceWaveFormat struct {
	tag, channels      uint16
	rate, bytesPerSec  uint32
	align, bits, extra uint16
}

type voiceWaveHeader struct {
	data             uintptr
	length, recorded uint32
	user             uintptr
	flags, loops     uint32
	next, reserved   uintptr
}

// recordVoicePCM captures a bounded mono utterance from Windows' default input device.
func recordVoicePCM(ctx context.Context) ([]int16, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	event, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(event)
	format := voiceWaveFormat{tag: 1, channels: 1, rate: voiceSampleRate, bytesPerSec: voiceSampleRate * 2, align: 2, bits: 16}
	var input uintptr
	open := voiceWinMM.NewProc("waveInOpen")
	code, _, _ := open.Call(uintptr(unsafe.Pointer(&input)), 0xffffffff,
		uintptr(unsafe.Pointer(&format)), uintptr(event), 0, 0x00050000) // WAVE_MAPPER, CALLBACK_EVENT
	if code != 0 {
		return nil, fmt.Errorf("waveInOpen: %d", code)
	}
	defer voiceWinMM.NewProc("waveInClose").Call(input)

	samples := make([]int16, voiceSampleRate*5)
	var pin runtime.Pinner
	pin.Pin(&samples[0])
	header := voiceWaveHeader{data: uintptr(unsafe.Pointer(&samples[0])), length: uint32(len(samples) * 2)}
	pin.Pin(&header)
	defer pin.Unpin()
	size := unsafe.Sizeof(header)
	if code, _, _ := voiceWinMM.NewProc("waveInPrepareHeader").Call(input, uintptr(unsafe.Pointer(&header)), size); code != 0 {
		return nil, fmt.Errorf("waveInPrepareHeader: %d", code)
	}
	defer voiceWinMM.NewProc("waveInUnprepareHeader").Call(input, uintptr(unsafe.Pointer(&header)), size)
	defer voiceWinMM.NewProc("waveInReset").Call(input)
	if code, _, _ := voiceWinMM.NewProc("waveInAddBuffer").Call(input, uintptr(unsafe.Pointer(&header)), size); code != 0 {
		return nil, fmt.Errorf("waveInAddBuffer: %d", code)
	}
	if code, _, _ := voiceWinMM.NewProc("waveInStart").Call(input); code != 0 {
		return nil, fmt.Errorf("waveInStart: %d", code)
	}

	deadline := time.Now().Add(7 * time.Second)
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		state, err := windows.WaitForSingleObject(event, 100)
		if err != nil {
			return nil, err
		}
		if state == windows.WAIT_OBJECT_0 && header.flags&1 != 0 { // WHDR_DONE
			return samples[:min(len(samples), int(header.recorded/2))], nil
		}
	}
	return nil, context.DeadlineExceeded
}
