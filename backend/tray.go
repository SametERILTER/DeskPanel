package main

import (
	_ "embed"
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

//go:embed icon.ico
var embeddedTrayIcon []byte

var (
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	advapi32                = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW       = advapi32.NewProc("RegOpenKeyExW")
	procRegCreateKeyExW     = advapi32.NewProc("RegCreateKeyExW")
	procRegQueryValueExW    = advapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW      = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW     = advapi32.NewProc("RegDeleteValueW")
	procRegCloseKey         = advapi32.NewProc("RegCloseKey")

	procGetConsoleWindow       = kernel32.NewProc("GetConsoleWindow")
	procGetConsoleProcessList  = kernel32.NewProc("GetConsoleProcessList")
	procSetConsoleTitleW       = kernel32.NewProc("SetConsoleTitleW")
	procAllocConsole           = kernel32.NewProc("AllocConsole")
	procFreeConsole            = kernel32.NewProc("FreeConsole")
	procGetStdHandle           = kernel32.NewProc("GetStdHandle")
	procGetConsoleMode         = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode         = kernel32.NewProc("SetConsoleMode")
	procSetConsoleCtrlHandler  = kernel32.NewProc("SetConsoleCtrlHandler")
	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procCreateMutexW           = kernel32.NewProc("CreateMutexW")
	procCreateEventW           = kernel32.NewProc("CreateEventW")
	procOpenEventW             = kernel32.NewProc("OpenEventW")
	procSetEvent               = kernel32.NewProc("SetEvent")
	procWaitForSingleObject    = kernel32.NewProc("WaitForSingleObject")

	procShowWindow               = user32.NewProc("ShowWindow")
	procIsIconic                 = user32.NewProc("IsIconic")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
	procCreateWindowExW          = user32.NewProc("CreateWindowExW")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procTranslateMessage         = user32.NewProc("TranslateMessage")
	procDispatchMessageW         = user32.NewProc("DispatchMessageW")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenuW              = user32.NewProc("AppendMenuW")
	procTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procLoadIconW                = user32.NewProc("LoadIconW")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	procMessageBoxW              = user32.NewProc("MessageBoxW")
)

const (
	SW_HIDE    = 0
	SW_SHOWNORMAL = 1
	SW_SHOW    = 5
	SW_RESTORE = 9

	WM_DESTROY       = 0x0002
	WM_NULL          = 0x0000
	WM_SETICON       = 0x0080
	WM_LBUTTONUP     = 0x0202
	WM_LBUTTONDBLCLK = 0x0203
	WM_RBUTTONUP     = 0x0205
	WM_USER          = 0x0400
	WM_TRAYICON      = WM_USER + 42

	ICON_SMALL = 0
	ICON_BIG   = 1

	SM_CXICON   = 11
	SM_CXSMICON = 49

	NIM_ADD    = 0x00000000
	NIM_MODIFY = 0x00000001
	NIM_DELETE = 0x00000002

	NIF_MESSAGE = 0x00000001
	NIF_ICON    = 0x00000002
	NIF_TIP     = 0x00000004
	NIF_INFO    = 0x00000010

	NIIF_INFO   = 0x00000001
	NIIF_NOSOUND = 0x00000010

	MF_STRING    = 0x00000000
	MF_GRAYED    = 0x00000001
	MF_DISABLED  = 0x00000002
	MF_CHECKED   = 0x00000008
	MF_SEPARATOR = 0x00000800

	TPM_LEFTALIGN   = 0x0000
	TPM_RIGHTBUTTON = 0x0002
	TPM_BOTTOMALIGN = 0x0020
	TPM_RETURNCMD   = 0x0100
	TPM_NONOTIFY    = 0x0080

	IDI_APPLICATION = 32512

	HKEY_CURRENT_USER = uintptr(0x80000001)
	KEY_READ          = 0x20019
	KEY_SET_VALUE     = 0x0002
	REG_SZ            = 1

	ERROR_ALREADY_EXISTS = syscall.Errno(183)
	EVENT_MODIFY_STATE   = 0x0002
	INFINITE             = 0xFFFFFFFF

	STD_INPUT_HANDLE       = ^uintptr(10) + 1 // (DWORD)-10
	ENABLE_QUICK_EDIT_MODE = 0x0040
	ENABLE_EXTENDED_FLAGS  = 0x0080

	menuIDToggleConsole = 1001
	menuIDPrintQR       = 1002
	menuIDAutoStart     = 1003
	menuIDExit          = 1004

	runRegistryPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	runRegistryName = "DeskPanel"
)

type trayGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         trayGUID
	HBalloonIcon     uintptr
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

var (
	trayMu              sync.Mutex
	trayHwnd            uintptr
	trayIconSmall       uintptr
	trayIconBig         uintptr
	consoleHwnd         uintptr
	ownsConsoleWindow   bool
	consoleHidden       bool
	shownMinimizeNotice bool
	wmTaskbarCreated    uint32
	trayTooltipText     string
	reprintQRCallback   func()
	singletonMutex      uintptr
	consoleInitOnce     sync.Once
	consoleCtrlCB       uintptr
	watcherStarted      bool
	findHwndMu          sync.Mutex
	findHwndMarker      string
	findHwndResult      uintptr
	findHwndCB          = syscall.NewCallback(findTerminalWindowProc)
)

func findTerminalWindowProc(hwnd uintptr, lParam uintptr) uintptr {
	visible, _, _ := procIsWindowVisible.Call(hwnd)
	if visible == 0 {
		return 1
	}
	var titleBuf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf)))
	if n == 0 {
		return 1
	}
	title := syscall.UTF16ToString(titleBuf[:n])
	if findHwndMarker != "" && strings.Contains(title, findHwndMarker) {
		cls := getWindowClassName(hwnd)
		if cls == "CASCADIA_HOSTING_WINDOW_CLASS" || cls == "ConsoleWindowClass" {
			findHwndResult = hwnd
			return 0
		}
	}
	return 1
}

func setTerminalTitle(title string) {
	titlePtr, _ := syscall.UTF16PtrFromString(title)
	procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(titlePtr)))
}

func locateTopLevelTerminalWindow() uintptr {
	cHwnd, _, _ := procGetConsoleWindow.Call()
	cls := getWindowClassName(cHwnd)
	if cHwnd != 0 && cls == "ConsoleWindowClass" {
		setTerminalTitle("DeskPanel Server")
		return cHwnd
	}

	marker := fmt.Sprintf("DeskPanel Server [%d]", os.Getpid())
	setTerminalTitle(marker)

	var found uintptr
	for i := 0; i < 20; i++ {
		findHwndMu.Lock()
		findHwndMarker = marker
		findHwndResult = 0
		procEnumWindows.Call(findHwndCB, 0)
		found = findHwndResult
		findHwndMu.Unlock()
		if found != 0 {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}

	setTerminalTitle("DeskPanel Server")
	return found
}

func hasArgFlag(flag string) bool {
	for _, arg := range os.Args[1:] {
		if strings.EqualFold(strings.TrimSpace(arg), flag) {
			return true
		}
	}
	return false
}

func getWindowClassName(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func getConsoleAttachedCount() int {
	var pids [16]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return int(n)
}

func startMinimizeWatcher() {
	trayMu.Lock()
	if watcherStarted || consoleHwnd == 0 || !ownsConsoleWindow {
		trayMu.Unlock()
		return
	}
	watcherStarted = true
	trayMu.Unlock()

	go func() {
		for {
			time.Sleep(120 * time.Millisecond)
			trayMu.Lock()
			cHwnd := consoleHwnd
			hidden := consoleHidden
			owns := ownsConsoleWindow
			trayMu.Unlock()
			if cHwnd != 0 && owns && !hidden {
				iconic, _, _ := procIsIconic.Call(cHwnd)
				if iconic != 0 {
					hideConsoleWindow(true)
				}
			}
		}
	}()
}

// ensureSingleInstance returns false if another DeskPanel server instance is already running,
// after signaling that existing instance to bring its console window to the front.
func ensureSingleInstance() bool {
	mutexName, _ := syscall.UTF16PtrFromString("Local\\DeskPanelServerSingleton")
	hMutex, _, err := procCreateMutexW.Call(0, 1, uintptr(unsafe.Pointer(mutexName)))
	if hMutex == 0 {
		return true
	}
	if err == ERROR_ALREADY_EXISTS {
		eventName, _ := syscall.UTF16PtrFromString("Local\\DeskPanelShowConsoleEvent")
		hEvt, _, _ := procOpenEventW.Call(EVENT_MODIFY_STATE, 0, uintptr(unsafe.Pointer(eventName)))
		if hEvt != 0 {
			procSetEvent.Call(hEvt)
			procCloseHandle.Call(hEvt)
		}
		procCloseHandle.Call(hMutex)
		return false
	}
	singletonMutex = hMutex

	go func() {
		eventName, _ := syscall.UTF16PtrFromString("Local\\DeskPanelShowConsoleEvent")
		hEvt, _, _ := procCreateEventW.Call(0, 0, 0, uintptr(unsafe.Pointer(eventName)))
		if hEvt == 0 {
			return
		}
		for {
			r, _, _ := procWaitForSingleObject.Call(hEvt, INFINITE)
			if r == 0 {
				showConsoleWindow()
			} else {
				time.Sleep(1 * time.Second)
			}
		}
	}()

	return true
}

func loadIconFromEmbeddedICO(targetSize int) uintptr {
	data := embeddedTrayIcon
	if len(data) < 22 {
		return 0
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	icoType := binary.LittleEndian.Uint16(data[2:4])
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if reserved != 0 || icoType != 1 || count <= 0 || len(data) < 6+count*16 {
		return 0
	}

	bestIdx := -1
	bestDiff := 999999
	for i := 0; i < count; i++ {
		entry := data[6+i*16 : 6+(i+1)*16]
		w := int(entry[0])
		if w == 0 {
			w = 256
		}
		diff := w - targetSize
		if diff < 0 {
			diff = -diff + 4 // slightly prefer downscaling over upscaling
		}
		if diff < bestDiff {
			bestDiff = diff
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return 0
	}

	entry := data[6+bestIdx*16 : 6+(bestIdx+1)*16]
	bytesInRes := binary.LittleEndian.Uint32(entry[8:12])
	imageOffset := binary.LittleEndian.Uint32(entry[12:16])
	if uint64(imageOffset)+uint64(bytesInRes) > uint64(len(data)) || bytesInRes == 0 {
		return 0
	}

	resSlice := data[imageOffset : imageOffset+bytesInRes]
	hIcon, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&resSlice[0])),
		uintptr(bytesInRes),
		1,
		0x00030000,
		uintptr(targetSize),
		uintptr(targetSize),
		0,
	)
	return hIcon
}

func disableConsoleQuickEdit() {
	hIn, _, _ := procGetStdHandle.Call(STD_INPUT_HANDLE)
	if hIn == 0 || hIn == ^uintptr(0) {
		return
	}
	var mode uint32
	r, _, _ := procGetConsoleMode.Call(hIn, uintptr(unsafe.Pointer(&mode)))
	if r == 0 {
		return
	}
	mode &^= ENABLE_QUICK_EDIT_MODE
	mode |= ENABLE_EXTENDED_FLAGS
	procSetConsoleMode.Call(hIn, uintptr(mode))
}

func initConsoleWindow(startMinimized bool) {
	smCxSm, _, _ := procGetSystemMetrics.Call(SM_CXSMICON)
	if smCxSm <= 0 {
		smCxSm = 16
	}
	smCxBig, _, _ := procGetSystemMetrics.Call(SM_CXICON)
	if smCxBig <= 0 {
		smCxBig = 32
	}

	trayIconSmall = loadIconFromEmbeddedICO(int(smCxSm))
	trayIconBig = loadIconFromEmbeddedICO(int(smCxBig))
	if trayIconSmall == 0 {
		trayIconSmall, _, _ = procLoadIconW.Call(0, IDI_APPLICATION)
	}
	if trayIconBig == 0 {
		trayIconBig = trayIconSmall
	}

	cHwnd, _, _ := procGetConsoleWindow.Call()
	className := getWindowClassName(cHwnd)
	attachedCount := getConsoleAttachedCount()
	standalone := attachedCount <= 1

	if startMinimized && standalone {
		if cHwnd != 0 && className == "ConsoleWindowClass" {
			consoleHwnd = cHwnd
			ownsConsoleWindow = true
			disableConsoleQuickEdit()
			procSendMessageW.Call(consoleHwnd, WM_SETICON, ICON_SMALL, trayIconSmall)
			procSendMessageW.Call(consoleHwnd, WM_SETICON, ICON_BIG, trayIconBig)
			procShowWindow.Call(consoleHwnd, SW_HIDE)
			consoleHidden = true
		} else {
			// Started silently in background (e.g. Windows Startup); allocate console lazily on demand
			procFreeConsole.Call()
			ownsConsoleWindow = true
			consoleHidden = true
		}
		return
	}

	if cHwnd != 0 && className == "ConsoleWindowClass" {
		setTerminalTitle("DeskPanel Server")
		consoleHwnd = cHwnd
		ownsConsoleWindow = standalone
		if ownsConsoleWindow {
			disableConsoleQuickEdit()
			procSendMessageW.Call(consoleHwnd, WM_SETICON, ICON_SMALL, trayIconSmall)
			procSendMessageW.Call(consoleHwnd, WM_SETICON, ICON_BIG, trayIconBig)
		}
		startMinimizeWatcher()
	} else if standalone {
		// Standalone double-click on Windows 11 (Windows Terminal / PseudoConsoleWindow)
		ownsConsoleWindow = true
		disableConsoleQuickEdit()
		go func() {
			hwnd := locateTopLevelTerminalWindow()
			if hwnd != 0 {
				trayMu.Lock()
				consoleHwnd = hwnd
				trayMu.Unlock()
				procSendMessageW.Call(hwnd, WM_SETICON, ICON_SMALL, trayIconSmall)
				procSendMessageW.Call(hwnd, WM_SETICON, ICON_BIG, trayIconBig)
				startMinimizeWatcher()
			}
		}()
	} else {
		setTerminalTitle("DeskPanel Server")
	}
}

func hideConsoleWindow(showHint bool) {
	trayMu.Lock()
	hwnd := consoleHwnd
	firstNotice := !shownMinimizeNotice && showHint
	if firstNotice {
		shownMinimizeNotice = true
	}
	if hwnd != 0 {
		procShowWindow.Call(hwnd, SW_HIDE)
		consoleHidden = true
	}
	tHwnd := trayHwnd
	trayMu.Unlock()

	if firstNotice && tHwnd != 0 {
		showTrayBalloon("DeskPanel", "Sunucu sistem tepsisinde çalışmaya devam ediyor.")
	}
}

func allocateConsoleOnDemand() uintptr {
	procFreeConsole.Call()
	r, _, _ := procAllocConsole.Call()
	if r == 0 {
		return 0
	}
	if conOut, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = conOut
		os.Stderr = conOut
		log.SetOutput(conOut)
	}
	if conIn, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
		os.Stdin = conIn
	}
	disableConsoleQuickEdit()
	procSetConsoleCtrlHandler.Call(consoleCtrlCB, 1)

	hwnd := locateTopLevelTerminalWindow()
	if hwnd != 0 {
		procSendMessageW.Call(hwnd, WM_SETICON, ICON_SMALL, trayIconSmall)
		procSendMessageW.Call(hwnd, WM_SETICON, ICON_BIG, trayIconBig)
	}
	return hwnd
}

func showConsoleWindow() {
	trayMu.Lock()
	hwnd := consoleHwnd
	owns := ownsConsoleWindow
	reprint := reprintQRCallback
	trayMu.Unlock()

	if hwnd == 0 && owns {
		newHwnd := allocateConsoleOnDemand()
		if newHwnd != 0 {
			trayMu.Lock()
			consoleHwnd = newHwnd
			consoleHidden = false
			trayMu.Unlock()
			startMinimizeWatcher()
			if reprint != nil {
				reprint()
			}
			procSetForegroundWindow.Call(newHwnd)
		}
		return
	}

	trayMu.Lock()
	if consoleHwnd != 0 {
		procShowWindow.Call(consoleHwnd, SW_SHOW)
		procShowWindow.Call(consoleHwnd, SW_RESTORE)
		procSetForegroundWindow.Call(consoleHwnd)
		consoleHidden = false
	}
	trayMu.Unlock()
}

func toggleConsoleWindow() {
	trayMu.Lock()
	hwnd := consoleHwnd
	hidden := consoleHidden
	owns := ownsConsoleWindow
	trayMu.Unlock()

	if hwnd == 0 {
		if owns {
			showConsoleWindow()
		} else if reprintQRCallback != nil {
			reprintQRCallback()
		}
		return
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	visible, _, _ := procIsWindowVisible.Call(hwnd)
	if hidden || visible == 0 || iconic != 0 {
		showConsoleWindow()
	} else {
		hideConsoleWindow(false)
	}
}

func copyUTF16Fixed(dst []uint16, s string) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	maxLen := len(dst) - 1
	if len(u16) > maxLen {
		copy(dst[:maxLen], u16[:maxLen])
		dst[maxLen] = 0
	} else {
		copy(dst, u16)
	}
}

func addOrUpdateTrayIcon(action uint32) {
	trayMu.Lock()
	hwnd := trayHwnd
	icon := trayIconSmall
	tip := trayTooltipText
	trayMu.Unlock()

	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	nid.UFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP
	nid.UCallbackMessage = WM_TRAYICON
	nid.HIcon = icon
	copyUTF16Fixed(nid.SzTip[:], tip)

	procShellNotifyIconW.Call(uintptr(action), uintptr(unsafe.Pointer(&nid)))
}

func showTrayBalloon(title, message string) {
	trayMu.Lock()
	hwnd := trayHwnd
	icon := trayIconSmall
	tip := trayTooltipText
	trayMu.Unlock()

	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	nid.UFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_INFO
	nid.UCallbackMessage = WM_TRAYICON
	nid.HIcon = icon
	nid.DwInfoFlags = NIIF_INFO | NIIF_NOSOUND
	copyUTF16Fixed(nid.SzTip[:], tip)
	copyUTF16Fixed(nid.SzInfoTitle[:], title)
	copyUTF16Fixed(nid.SzInfo[:], message)

	procShellNotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(&nid)))
}

func removeTrayIcon() {
	trayMu.Lock()
	hwnd := trayHwnd
	trayMu.Unlock()
	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	procShellNotifyIconW.Call(NIM_DELETE, uintptr(unsafe.Pointer(&nid)))
}

func resolvePersistentExePath() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	exePath, _ = filepath.Abs(exePath)
	tempDir, _ := filepath.Abs(os.TempDir())

	// If running via `go run .`, os.Executable() is inside %TEMP%\go-build...
	if tempDir != "" && strings.HasPrefix(strings.ToLower(exePath), strings.ToLower(tempDir)) {
		cwd, err := os.Getwd()
		if err == nil {
			for _, candidate := range []string{"DeskPanel.exe", "backend.exe"} {
				full := filepath.Join(cwd, candidate)
				if _, statErr := os.Stat(full); statErr == nil {
					return full, nil
				}
			}
		}
		return "", fmt.Errorf("geçici derleme (go run) üzerinden otomatik başlatma kaydedilemez. Lütfen önce DeskPanel.exe dosyasını çalıştırın")
	}
	return exePath, nil
}

func isAutoStartEnabled() bool {
	subKey, _ := syscall.UTF16PtrFromString(runRegistryPath)
	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(
		HKEY_CURRENT_USER,
		uintptr(unsafe.Pointer(subKey)),
		0,
		KEY_READ,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	valName, _ := syscall.UTF16PtrFromString(runRegistryName)
	var dataType uint32
	var dataSize uint32
	ret, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		uintptr(unsafe.Pointer(&dataType)),
		0,
		uintptr(unsafe.Pointer(&dataSize)),
	)
	return ret == 0 && dataSize > 2
}

func setAutoStartEnabled(enable bool) error {
	subKey, _ := syscall.UTF16PtrFromString(runRegistryPath)
	var hKey uintptr
	var disposition uint32
	ret, _, _ := procRegCreateKeyExW.Call(
		HKEY_CURRENT_USER,
		uintptr(unsafe.Pointer(subKey)),
		0,
		0,
		0,
		KEY_SET_VALUE|KEY_READ,
		0,
		uintptr(unsafe.Pointer(&hKey)),
		uintptr(unsafe.Pointer(&disposition)),
	)
	if ret != 0 {
		return fmt.Errorf("registry açılamadı (kod %d)", ret)
	}
	defer procRegCloseKey.Call(hKey)

	valName, _ := syscall.UTF16PtrFromString(runRegistryName)
	if !enable {
		procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valName)))
		return nil
	}

	exePath, err := resolvePersistentExePath()
	if err != nil {
		return err
	}

	cmdValue := fmt.Sprintf(`powershell.exe -NoProfile -WindowStyle Hidden -Command "Start-Process -FilePath '%s' -ArgumentList '--minimized' -WindowStyle Hidden"`, strings.ReplaceAll(exePath, "'", "''"))
	u16, err := syscall.UTF16FromString(cmdValue)
	if err != nil {
		return err
	}
	byteLen := uint32(len(u16) * 2)
	ret, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		REG_SZ,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(byteLen),
	)
	if ret != 0 {
		return fmt.Errorf("registry yazılamadı (kod %d)", ret)
	}
	return nil
}

func showTrayContextMenu(hwnd uintptr) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	trayMu.Lock()
	tip := trayTooltipText
	cHwnd := consoleHwnd
	hidden := consoleHidden
	trayMu.Unlock()

	headerStr, _ := syscall.UTF16PtrFromString(tip)
	procAppendMenuW.Call(hMenu, MF_STRING|MF_GRAYED|MF_DISABLED, 0, uintptr(unsafe.Pointer(headerStr)))
	procAppendMenuW.Call(hMenu, MF_SEPARATOR, 0, 0)

	if cHwnd != 0 || ownsConsoleWindow {
		toggleText := "Terminali Gizle"
		if cHwnd == 0 || hidden {
			toggleText = "Terminali Göster"
		} else {
			visible, _, _ := procIsWindowVisible.Call(cHwnd)
			iconic, _, _ := procIsIconic.Call(cHwnd)
			if visible == 0 || iconic != 0 {
				toggleText = "Terminali Göster"
			}
		}
		togglePtr, _ := syscall.UTF16PtrFromString(toggleText)
		procAppendMenuW.Call(hMenu, MF_STRING, menuIDToggleConsole, uintptr(unsafe.Pointer(togglePtr)))
	}

	qrPtr, _ := syscall.UTF16PtrFromString("QR Kodu Göster")
	procAppendMenuW.Call(hMenu, MF_STRING, menuIDPrintQR, uintptr(unsafe.Pointer(qrPtr)))

	autoFlags := uintptr(MF_STRING)
	if isAutoStartEnabled() {
		autoFlags |= MF_CHECKED
	}
	autoPtr, _ := syscall.UTF16PtrFromString("Windows Açılışında Başlat")
	procAppendMenuW.Call(hMenu, autoFlags, menuIDAutoStart, uintptr(unsafe.Pointer(autoPtr)))

	procAppendMenuW.Call(hMenu, MF_SEPARATOR, 0, 0)

	exitPtr, _ := syscall.UTF16PtrFromString("Çıkış")
	procAppendMenuW.Call(hMenu, MF_STRING, menuIDExit, uintptr(unsafe.Pointer(exitPtr)))

	var pt POINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		TPM_BOTTOMALIGN|TPM_LEFTALIGN|TPM_RIGHTBUTTON|TPM_RETURNCMD|TPM_NONOTIFY,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		hwnd,
		0,
	)
	procPostMessageW.Call(hwnd, WM_NULL, 0, 0)

	switch cmd {
	case menuIDToggleConsole:
		toggleConsoleWindow()
	case menuIDPrintQR:
		trayMu.Lock()
		hadConsole := consoleHwnd != 0
		trayMu.Unlock()
		showConsoleWindow()
		if hadConsole && reprintQRCallback != nil {
			reprintQRCallback()
		}
	case menuIDAutoStart:
		currentlyOn := isAutoStartEnabled()
		if err := setAutoStartEnabled(!currentlyOn); err != nil {
			errTitle, _ := syscall.UTF16PtrFromString("DeskPanel")
			errMsg, _ := syscall.UTF16PtrFromString(err.Error())
			procMessageBoxW.Call(0, uintptr(unsafe.Pointer(errMsg)), uintptr(unsafe.Pointer(errTitle)), 0x30)
		}
	case menuIDExit:
		removeTrayIcon()
		os.Exit(0)
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if wmTaskbarCreated != 0 && msg == wmTaskbarCreated {
		addOrUpdateTrayIcon(NIM_ADD)
		return 0
	}
	switch msg {
	case WM_TRAYICON:
		switch uint32(lParam) {
		case WM_LBUTTONUP, WM_LBUTTONDBLCLK:
			toggleConsoleWindow()
		case WM_RBUTTONUP:
			showTrayContextMenu(hwnd)
		}
		return 0
	case WM_DESTROY:
		removeTrayIcon()
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func initEarlyConsole() {
	consoleInitOnce.Do(func() {
		initConsoleWindow(hasArgFlag("--minimized"))
		consoleCtrlCB = syscall.NewCallback(func(ctrlType uint32) uintptr {
			removeTrayIcon()
			return 0
		})
		procSetConsoleCtrlHandler.Call(consoleCtrlCB, 1)
	})
}

func showFatalErrorBox(msg string) {
	errTitle, _ := syscall.UTF16PtrFromString("DeskPanel Server")
	errMsg, _ := syscall.UTF16PtrFromString(msg)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(errMsg)), uintptr(unsafe.Pointer(errTitle)), 0x10)
}

func startSystemTray(localIP, port string, onPrintQR func()) {
	initEarlyConsole()

	trayMu.Lock()
	trayTooltipText = fmt.Sprintf("DeskPanel • %s:%s", localIP, port)
	reprintQRCallback = onPrintQR
	trayMu.Unlock()

	startMinimizeWatcher()

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		taskbarMsgStr, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		tbMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(taskbarMsgStr)))
		wmTaskbarCreated = uint32(tbMsg)

		hInstance, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("DeskPanelTrayHiddenWndClass")

		var wc wndClassExW
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		wc.LpfnWndProc = syscall.NewCallback(trayWndProc)
		wc.HInstance = hInstance
		wc.HIcon = trayIconBig
		wc.HIconSm = trayIconSmall
		wc.LpszClassName = className

		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		wndTitle, _ := syscall.UTF16PtrFromString("DeskPanelTray")
		hwnd, _, _ := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(wndTitle)),
			0,
			0, 0, 0, 0,
			0, 0, hInstance, 0,
		)
		if hwnd == 0 {
			return
		}

		trayMu.Lock()
		trayHwnd = hwnd
		trayMu.Unlock()

		addOrUpdateTrayIcon(NIM_ADD)

		var m winMsg
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
}
