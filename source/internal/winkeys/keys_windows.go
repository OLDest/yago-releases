package winkeys

import (
	"context"
	"golang.org/x/sys/windows"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var user = windows.NewLazySystemDLL("user32.dll")
var register = user.NewProc("RegisterHotKey")
var unregister = user.NewProc("UnregisterHotKey")
var getMessage = user.NewProc("GetMessageW")
var peekMessage = user.NewProc("PeekMessageW")
var postMessage = user.NewProc("PostThreadMessageW")
var common = windows.NewLazySystemDLL("comctl32.dll")
var setSubclass = common.NewProc("SetWindowSubclass")
var defSubclass = common.NewProc("DefSubclassProc")
var targets sync.Map
var callback = syscall.NewCallback(func(hwnd, msg, wp, lp, id, ref uintptr) uintptr {
	if v, ok := targets.Load(hwnd); ok {
		if msg == 0x319 {
			if command := AppCommand(lp); command != "" && v.(func(string) bool)(command) {
				return 1
			}
		}
		if msg == 0x82 {
			targets.Delete(hwnd)
		}
	}
	r, _, _ := defSubclass.Call(hwnd, msg, wp, lp)
	return r
})

// Attach must run on the native window thread (Gio Window.Run).
func Attach(hwnd uintptr, volume *atomic.Bool, emit func(string)) bool {
	targets.Store(hwnd, func(command string) bool {
		if isVolume(command) && !volume.Load() {
			return false
		}
		emit(command)
		return true
	})
	r, _, _ := setSubclass.Call(hwnd, callback, 0x5941474F, 0)
	if r == 0 {
		targets.Delete(hwnd)
	}
	return r != 0
}

type message struct {
	HWND           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}
type Status struct {
	Unavailable []string
	thread      uint32
	done        <-chan struct{}
}

func isVolume(command string) bool {
	return command == "volume-up" || command == "volume-down" || command == "mute"
}

const refreshVolume = 0x8001

func (s Status) RefreshVolume() bool {
	r, _, _ := postMessage.Call(uintptr(s.thread), refreshVolume, 0, 0)
	return r != 0
}

func Start(ctx context.Context, volume *atomic.Bool, emit func(string), report func([]string)) <-chan Status {
	ready := make(chan Status, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		done := make(chan struct{})
		defer close(done)
		var m message
		peekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 0)
		thread := windows.GetCurrentThreadId()
		bindings := Bindings()
		bound := make([]bool, len(bindings))
		update := func(onlyVolume bool) []string {
			var missing []string
			for i, b := range bindings {
				if isVolume(b.Command) {
					if !volume.Load() {
						if bound[i] {
							unregister.Call(0, uintptr(i+1))
							bound[i] = false
						}
						continue
					}
				} else if onlyVolume {
					continue
				}
				if bound[i] {
					continue
				}
				flags := b.Modifiers
				if b.Command != "volume-up" && b.Command != "volume-down" {
					flags |= 0x4000
				}
				r, _, _ := register.Call(0, uintptr(i+1), flags, b.Key)
				if r != 0 {
					bound[i] = true
				} else {
					missing = append(missing, b.Name)
				}
			}
			return missing
		}
		defer func() {
			for i, registered := range bound {
				if registered {
					unregister.Call(0, uintptr(i+1))
				}
			}
		}()
		ready <- Status{update(false), thread, done}
		go func() {
			select {
			case <-ctx.Done():
				postMessage.Call(uintptr(thread), 0x12, 0, 0)
			case <-done:
			}
		}()
		for {
			r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			if m.Message == refreshVolume {
				if missing := update(true); len(missing) > 0 && report != nil {
					report(missing)
				}
			}
			if m.Message == 0x312 {
				if id := int(m.WParam); id > 0 && id <= len(bindings) {
					command := bindings[id-1].Command
					if !isVolume(command) || volume.Load() {
						emit(command)
					}
				}
			}
		}
	}()
	return ready
}
