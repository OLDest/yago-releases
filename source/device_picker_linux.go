//go:build linux && !android

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const folderTitle = "Выберите папку с музыкой"

var errNoFolderPortal = errors.New("Выбор папки через XDG Desktop Portal недоступен")

func chooseDesktopMusicFolder(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path, err := portalMusicFolder(ctx)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if !errors.Is(err, errNoFolderPortal) {
		return path, err
	}
	// Some desktop environments ship a graphical helper without a portal.
	for _, args := range [][]string{
		{"zenity", "--file-selection", "--directory", "--title", folderTitle},
		{"kdialog", "--title", folderTitle, "--getexistingdirectory", "."},
	} {
		binary, err := exec.LookPath(args[0])
		if err != nil {
			continue
		}
		output, err := exec.CommandContext(ctx, binary, args[1:]...).Output()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == nil {
			// Remove only the line terminator. Trailing spaces can be part of a directory name.
			return checkedMusicFolder(strings.TrimSuffix(string(output), "\n"))
		}
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			return "", nil
		}
	}
	return "", errors.New("Не удалось выбрать папку. Нужен XDG Desktop Portal, Zenity или KDialog")
}

func checkedMusicFolder(path string) (string, error) {
	if !strings.HasPrefix(path, "/") || strings.ContainsRune(path, 0) {
		return "", errors.New("Выберите локальную папку с музыкой")
	}
	return path, nil
}

func folderPortalResult(body []any) (string, error) {
	failed := errors.New("Не удалось получить папку от XDG Desktop Portal")
	if len(body) != 2 {
		return "", failed
	}
	status, ok := body[0].(uint32)
	if !ok {
		return "", failed
	}
	if status == 1 {
		return "", nil
	}
	results, _ := body[1].(map[string]dbus.Variant)
	uris, ok := results["uris"].Value().([]string)
	if status != 0 || !ok || len(uris) != 1 {
		return "", failed
	}
	u, err := url.Parse(uris[0])
	if err != nil || u.Scheme != "file" || u.User != nil || u.Host != "" && u.Host != "localhost" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("Выберите локальную папку с музыкой")
	}
	return checkedMusicFolder(u.Path)
}

func portalMusicFolder(ctx context.Context) (string, error) {
	const (
		desktop = "org.freedesktop.portal.Desktop"
		chooser = "org.freedesktop.portal.FileChooser"
		request = "org.freedesktop.portal.Request"
	)
	bus, err := dbus.SessionBusPrivateNoAutoStartup()
	if err != nil {
		return "", errNoFolderPortal
	}
	defer bus.Close()
	if bus.Auth(nil) != nil || bus.Hello() != nil {
		return "", errNoFolderPortal
	}
	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	obj := bus.Object(desktop, "/org/freedesktop/portal/desktop")
	var version dbus.Variant
	if obj.CallWithContext(startup, "org.freedesktop.DBus.Properties.Get", 0, chooser, "version").Store(&version) != nil {
		return "", errNoFolderPortal
	}
	// Earlier portals silently ignore directory=true and select a file.
	if v, ok := version.Value().(uint32); !ok || v < 3 {
		return "", errNoFolderPortal
	}
	var owner string
	if bus.BusObject().CallWithContext(startup, "org.freedesktop.DBus.GetNameOwner", 0, desktop).Store(&owner) != nil {
		return "", errNoFolderPortal
	}

	// Register before opening. The response can arrive before OpenFile returns.
	signals := make(chan *dbus.Signal, 4)
	bus.Signal(signals)
	if bus.AddMatchSignalContext(startup, dbus.WithMatchSender(owner), dbus.WithMatchInterface(request), dbus.WithMatchMember("Response")) != nil {
		return "", errNoFolderPortal
	}
	if bus.AddMatchSignalContext(startup, dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, desktop)) != nil {
		return "", errNoFolderPortal
	}
	opts := map[string]dbus.Variant{"directory": dbus.MakeVariant(true), "handle_token": dbus.MakeVariant("yago_" + rand.Text())}
	var handle dbus.ObjectPath
	if obj.CallWithContext(startup, chooser+".OpenFile", 0, "", folderTitle, opts).Store(&handle) != nil || !handle.IsValid() {
		return "", errNoFolderPortal
	}
	cancel()
	for {
		select {
		case <-ctx.Done():
			stop, done := context.WithTimeout(context.Background(), time.Second)
			bus.Object(owner, handle).CallWithContext(stop, request+".Close", 0)
			done()
			return "", ctx.Err()
		case s, ok := <-signals:
			if !ok || s == nil || s.Sender == "org.freedesktop.DBus" && s.Name == "org.freedesktop.DBus.NameOwnerChanged" {
				return "", errors.New("Окно выбора папки недоступно")
			}
			if s.Sender == owner && s.Path == handle && s.Name == request+".Response" {
				return folderPortalResult(s.Body)
			}
		}
	}
}
