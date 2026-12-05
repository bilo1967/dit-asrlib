//go:build desktop

package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func main() {
	if err := runDesktop(); err != nil {
		title, _ := syscall.UTF16PtrFromString("Demo Kroko")
		message, _ := syscall.UTF16PtrFromString(err.Error())
		box := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
		_, _, _ = box.Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)), 0x10)
		os.Exit(1)
	}
}

func runDesktop() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	base := flag.String("base", filepath.Dir(executable), "directory contenente kroko-pro e la cache dei modelli")
	port := flag.Int("port", 8765, "porta HTTP locale")
	flag.Parse()
	demo, err := startDemo(*base, *port)
	if err != nil {
		return fmt.Errorf("Impossibile avviare la demo in %s: %w", *base, err)
	}
	defer demo.close()

	app := application.New(application.Options{
		Name:        "Demo Kroko",
		Description: "Trascrizione dal microfono con Kroko",
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Demo Kroko",
		URL:       demo.url,
		Width:     1050,
		Height:    720,
		MinWidth:  650,
		MinHeight: 480,
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionMicrophone: application.PermissionAllow,
			application.PermissionCamera:     application.PermissionDeny,
		},
	})
	return app.Run()
}
