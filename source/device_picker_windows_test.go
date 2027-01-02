package main

import (
	"context"
	"testing"

	"golang.org/x/sys/windows"
)

func TestFolderDialogCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if path, err := chooseDesktopMusicFolder(ctx); path != "" || err != context.Canceled {
		t.Fatalf("cancel before opening = %q, %v", path, err)
	}

	// Simulate IModalWindow.Show without any interactive dialogs.
	for _, tc := range []struct {
		result uintptr
		want   error
	}{
		{0x800704c7, nil}, // user clicked Cancel
		{0x80004005, errFolderDialog},
	} {
		methods := folderDialogMethods{show: windows.NewCallback(func(_, _ uintptr) uintptr {
			return tc.result
		})}
		dialog := folderDialog{vt: &methods}
		if path, err := dialog.pick(context.Background(), 0); path != "" || err != tc.want {
			t.Fatalf("Show returned %#x, got %q, %v", tc.result, path, err)
		}
	}
}
