package main

import (
	"io"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/layout"
)

// copyDeviceCode copies a newly displayed Yandex code once, through Gio on both platforms.
func (u *UI) copyDeviceCode(gtx layout.Context) {
	code := u.pendingClipboardCode
	u.pendingClipboardCode = ""
	if code == "" || code != u.code || !u.authBusy {
		return
	}
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(code))})
	u.status = "Код скопирован в буфер. Откройте ya.ru/device и вставьте его."
}
