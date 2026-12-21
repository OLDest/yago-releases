package main

import (
	"testing"

	"gioui.org/io/input"
	"gioui.org/layout"
	"yago/internal/music"
)

// TestDeviceCodeCopiesOnce verifies displayed codes are copied without touching the OS clipboard.
func TestDeviceCodeCopiesOnce(t *testing.T) {
	u := &UI{gen: 4}
	var router input.Router
	gtx := layout.Context{Source: router.Source()}
	u.handle(event{kind: "code", gen: 4, code: music.DeviceCode{User: "ABCD-EFGH"}})
	u.copyDeviceCode(gtx)
	mime, content, ok := router.WriteClipboard()
	if !ok || mime != "application/text" || string(content) != "ABCD-EFGH" {
		t.Fatal("displayed device code was not queued for copying")
	}
	u.copyDeviceCode(gtx)
	if _, _, ok := router.WriteClipboard(); ok {
		t.Fatal("another frame overwrote the clipboard again")
	}
	u.handle(event{kind: "code", gen: 3, code: music.DeviceCode{User: "STALE"}})
	u.copyDeviceCode(gtx)
	if _, _, ok := router.WriteClipboard(); ok || u.code != "ABCD-EFGH" {
		t.Fatal("stale login response replaced the active device code")
	}
}

// TestCancelledDeviceCodeDoesNotCopy ensures closing login cancels pending clipboard writes.
func TestCancelledDeviceCodeDoesNotCopy(t *testing.T) {
	u := &UI{gen: 1}
	var router input.Router
	u.handle(event{kind: "code", gen: 1, code: music.DeviceCode{User: "CANCELLED"}})
	u.code, u.authBusy = "", false
	u.copyDeviceCode(layout.Context{Source: router.Source()})
	if _, _, ok := router.WriteClipboard(); ok || u.pendingClipboardCode != "" {
		t.Fatal("cancelled login copied or retained its code")
	}
}
