package main

import (
	"context"
	"errors"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// IFileOpenDialog inherits IFileDialog, IModalWindow and IUnknown. Keep only
// the part of each COM vtable needed to select a filesystem directory.
type folderDialog struct{ vt *folderDialogMethods }

type folderDialogMethods struct {
	_                      [2]uintptr
	release, show          uintptr
	_                      [5]uintptr
	setOptions, getOptions uintptr
	_                      [6]uintptr
	setTitle               uintptr
	_                      [2]uintptr
	getResult              uintptr
}

type folderItem struct {
	vt *struct {
		_              [2]uintptr
		release        uintptr
		_              [2]uintptr
		getDisplayName uintptr
	}
}

var (
	errFolderDialog   = errors.New("Не удалось открыть окно выбора папки Windows")
	newFolderDialog   = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	folderUser32      = windows.NewLazySystemDLL("user32.dll")
	folderWindows     = folderUser32.NewProc("EnumThreadWindows")
	postFolderMessage = folderUser32.NewProc("PostMessageW")
	closeFolderWindow = windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		var class [16]uint16
		n, _ := windows.GetClassName(windows.HWND(hwnd), &class[0], int32(len(class)))
		if n > 0 && windows.UTF16ToString(class[:n]) == "#32770" {
			postFolderMessage.Call(hwnd, 0x10, 0, 0) // WM_CLOSE
		}
		return 1
	})
)

// Never call the dialog's COM interface from another apartment. Only post
// WM_CLOSE to dialog windows on the locked picker thread, including when
// cancellation races the creation of the native window.
func (d *folderDialog) show(ctx context.Context, owner windows.HWND) uint32 {
	thread := windows.GetCurrentThreadId()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-stop:
			return
		case <-ctx.Done():
		}
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			folderWindows.Call(uintptr(thread), closeFolderWindow, 0)
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()
	hr, _, _ := syscall.SyscallN(d.vt.show, uintptr(unsafe.Pointer(d)), uintptr(owner))
	close(stop)
	<-done
	return uint32(hr)
}

func chooseDesktopMusicFolder(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && err != syscall.Errno(1) { // S_FALSE also requires CoUninitialize.
		return "", errFolderDialog
	}
	defer windows.CoUninitialize()
	clsid, _ := windows.GUIDFromString("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}")
	iid, _ := windows.GUIDFromString("{D57C7288-D4AD-4768-BE02-9D969532D960}")
	var dialog *folderDialog
	hr, _, _ := newFolderDialog.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&dialog)))
	if int32(hr) < 0 || dialog == nil {
		return "", errFolderDialog
	}
	defer syscall.SyscallN(dialog.vt.release, uintptr(unsafe.Pointer(dialog)))
	var options uint32
	hr, _, _ = syscall.SyscallN(dialog.vt.getOptions, uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(&options)))
	if int32(hr) < 0 {
		return "", errFolderDialog
	}
	// FOS_PICKFOLDERS, FORCEFILESYSTEM, PATHMUSTEXIST, NOCHANGEDIR, DONTADDTORECENT.
	options |= 0x20 | 0x40 | 0x800 | 0x8 | 0x02000000
	hr, _, _ = syscall.SyscallN(dialog.vt.setOptions, uintptr(unsafe.Pointer(dialog)), uintptr(options))
	if int32(hr) < 0 {
		return "", errFolderDialog
	}
	title, _ := windows.UTF16PtrFromString("Выберите папку с музыкой")
	syscall.SyscallN(dialog.vt.setTitle, uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(title)))
	owner := windows.GetForegroundWindow()
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(owner, &pid); err != nil || pid != windows.GetCurrentProcessId() {
		owner = 0
	}
	return dialog.pick(ctx, owner)
}

func (dialog *folderDialog) pick(ctx context.Context, owner windows.HWND) (string, error) {
	result := dialog.show(ctx, owner)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if result == 0x800704c7 { // HRESULT_FROM_WIN32(ERROR_CANCELLED)
		return "", nil
	}
	if int32(result) < 0 {
		return "", errFolderDialog
	}
	var item *folderItem
	hr, _, _ := syscall.SyscallN(dialog.vt.getResult, uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 || item == nil {
		return "", errFolderDialog
	}
	defer syscall.SyscallN(item.vt.release, uintptr(unsafe.Pointer(item)))
	var path *uint16
	const fileSystemPath = 0x80058000 // SIGDN_FILESYSPATH
	hr, _, _ = syscall.SyscallN(item.vt.getDisplayName, uintptr(unsafe.Pointer(item)), fileSystemPath, uintptr(unsafe.Pointer(&path)))
	if int32(hr) < 0 || path == nil {
		return "", errors.New("Выберите папку в файловой системе")
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString(path), nil
}
