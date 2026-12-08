package main

import (
	"embed"
	"os"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

const appWindowTitle = "AutoWallpaper"

func main() {
	// 单实例检测：若已有实例运行，唤醒旧窗口并退出
	mutexHandle, alreadyRunning := acquireSingleInstanceLock(`Local\AutoWallpaper_SingleInstance_Lock`)
	if alreadyRunning {
		activateExistingWindow(appWindowTitle)
		os.Exit(0)
	}
	if mutexHandle != 0 {
		defer syscall.CloseHandle(syscall.Handle(mutexHandle))
	}

	isSilent := false
	for _, arg := range os.Args[1:] {
		if arg == "--silent" {
			isSilent = true
			break
		}
	}

	app := NewApp()

	err := wails.Run(&options.App{
		Title:             appWindowTitle,
		Width:             1020,
		Height:            680,
		MinWidth:          920,
		MinHeight:         620,
		StartHidden:       isSilent,
		HideWindowOnClose: true,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 7, G: 11, B: 22, A: 1},
		OnStartup:        app.startup,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.Dark,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}

// acquireSingleInstanceLock 创建命名互斥锁，返回锁句柄及是否已存在实例
func acquireSingleInstanceLock(mutexName string) (uintptr, bool) {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	createMutexW := kernel32.NewProc("CreateMutexW")

	namePtr, err := syscall.UTF16PtrFromString(mutexName)
	if err != nil {
		return 0, false
	}

	const errorAlreadyExists = 183
	handle, _, lastErr := createMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if handle != 0 && lastErr == syscall.Errno(errorAlreadyExists) {
		_ = syscall.CloseHandle(syscall.Handle(handle))
		return 0, true
	}
	return handle, false
}

// activateExistingWindow 唤醒已隐藏在托盘或最小化的主窗口
func activateExistingWindow(title string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	findWindowW := user32.NewProc("FindWindowW")
	showWindow := user32.NewProc("ShowWindow")
	setForegroundWindow := user32.NewProc("SetForegroundWindow")

	titlePtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}

	hwnd, _, _ := findWindowW.Call(0, uintptr(unsafe.Pointer(titlePtr)))
	if hwnd != 0 {
		const (
			swShow    = 5
			swRestore = 9
		)
		showWindow.Call(hwnd, swShow)
		showWindow.Call(hwnd, swRestore)
		setForegroundWindow.Call(hwnd)
	}
}
