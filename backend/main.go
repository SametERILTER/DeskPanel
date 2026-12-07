package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/gorilla/websocket"
	"github.com/kbinani/screenshot"
	"github.com/lxn/win"
	"github.com/mdp/qrterminal/v3"
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	procEnumWindows      = user32.NewProc("EnumWindows")
	procGetWindowTextW   = user32.NewProc("GetWindowTextW")
	procIsWindowVisible  = user32.NewProc("IsWindowVisible")
	procGetWindowRect    = user32.NewProc("GetWindowRect")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procGetWindow        = user32.NewProc("GetWindow")
	procGetWindowLongW   = user32.NewProc("GetWindowLongW")
	procPostMessageW     = user32.NewProc("PostMessageW")
	procSendMessageW     = user32.NewProc("SendMessageW")

	procGetCursorPos = user32.NewProc("GetCursorPos")
	procMouseEvent   = user32.NewProc("mouse_event")

	dwmapi                    = syscall.NewLazyDLL("dwmapi.dll")
	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
	procSendInput             = user32.NewProc("SendInput")

	psapi                        = syscall.NewLazyDLL("psapi.dll")
	procGetModuleBaseNameW       = psapi.NewProc("GetModuleBaseNameW")
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcess              = kernel32.NewProc("OpenProcess")
	procCloseHandle              = kernel32.NewProc("CloseHandle")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")

	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")

	ole32                = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32.NewProc("CoUninitialize")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")

	powrprof            = syscall.NewLazyDLL("powrprof.dll")
	procSetSuspendState = powrprof.NewProc("SetSuspendState")

	winmm              = syscall.NewLazyDLL("winmm.dll")
	procTimeBeginPeriod = winmm.NewProc("timeBeginPeriod")
	procTimeEndPeriod   = winmm.NewProc("timeEndPeriod")
)

type MEMORYSTATUSEX struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type FILETIME struct {
	LowDateTime  uint32
	HighDateTime uint32
}

var (
	cachedCpuName  string = "CPU"
	cachedGpuName  string = "GPU"
	cachedGpuTemp  string = "0"
	cachedGpuUse   string = "0"
	currentCpuLoad string = "0"
	statsMutex     sync.RWMutex
)

type POINT struct {
	X, Y int32
}

const (
	GW_OWNER         = 4
	GWL_EXSTYLE      = int(-20)
	WS_EX_TOOLWINDOW = 0x00000080
	DWMWA_CLOAKED    = 14
	WM_CLOSE         = 0x0010

	INPUT_KEYBOARD      = 1
	KEYEVENTF_UNICODE   = 0x0004
	KEYEVENTF_KEYUP     = 0x0002
	VK_BACK             = 0x08
	VK_TAB              = 0x09
	VK_RETURN           = 0x0D
	VK_SHIFT            = 0x10
	VK_CONTROL          = 0x11
	VK_MENU             = 0x12
	VK_ESCAPE           = 0x1B
	VK_SPACE            = 0x20
	VK_PRIOR            = 0x21
	VK_NEXT             = 0x22
	VK_END              = 0x23
	VK_HOME             = 0x24
	VK_LEFT             = 0x25
	VK_UP               = 0x26
	VK_RIGHT            = 0x27
	VK_DOWN             = 0x28
	VK_DELETE           = 0x2E
	VK_LWIN             = 0x5B
	VK_F1               = 0x70
	VK_F4               = 0x73
	VK_F5               = 0x74
	VK_VOLUME_MUTE      = 0xAD
	VK_VOLUME_DOWN      = 0xAE
	VK_VOLUME_UP        = 0xAF
	VK_MEDIA_NEXT_TRACK = 0xB0
	VK_MEDIA_PREV_TRACK = 0xB1
	VK_MEDIA_PLAY_PAUSE = 0xB3
	VK_OEM_3            = 0xC0

	INPUT_MOUSE           = 0
	MOUSEEVENTF_MOVE      = 0x0001
	MOUSEEVENTF_LEFTDOWN  = 0x0002
	MOUSEEVENTF_LEFTUP    = 0x0004
	MOUSEEVENTF_RIGHTDOWN = 0x0008
	MOUSEEVENTF_RIGHTUP   = 0x0010
	MOUSEEVENTF_WHEEL     = 0x0800
)

type MOUSEINPUT struct {
	Dx        int32
	Dy        int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type KEYBDINPUT struct {
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

// Global INPUT struct that works on both 32-bit and 64-bit Windows
type INPUT struct {
	Type    uint32
	Padding uint32
	Data    [32]byte
}

func mouseEvent(flags uint32, dx, dy int32, data uint32) {
	var in INPUT
	in.Type = INPUT_MOUSE
	mi := (*MOUSEINPUT)(unsafe.Pointer(&in.Data[0]))
	mi.Dx = dx
	mi.Dy = dy
	mi.MouseData = data
	mi.Flags = flags
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), uintptr(unsafe.Sizeof(in)))
}

// mouseSmoother: ağ paket patlamalarına (Wi-Fi burst) dayanıklı sabit hızlı oynatıcı.
// Aynı TCP segmentinde arka arkaya (<3ms) gelen paketleri tek patlama sayar,
// gerçek ağ geliş aralığını ölçer ve bir sonraki paket gelene kadar imleci
// duraksamadan (sabit hız + yumuşak kuyruk ile) akıcı biçimde ilerletir.
type mouseSmoother struct {
	mu               sync.Mutex
	remX             float64
	remY             float64
	velX             float64
	velY             float64
	fracX            float64
	fracY            float64
	lastArrival      time.Time
	lastBurstArrival time.Time
	avgBurstMs       float64
	avgJitterMs      float64
	wakeCh           chan struct{}
	stopCh           chan struct{}
}

const (
	smootherTick      = 4 * time.Millisecond // ~250Hz oynatma
	smootherTickMs    = 4.0
	smootherIdleAfter = 140 * time.Millisecond
)

func newMouseSmoother() *mouseSmoother {
	ms := &mouseSmoother{
		avgBurstMs:  18.0,
		avgJitterMs: 6.0,
		wakeCh:      make(chan struct{}, 1),
		stopCh:      make(chan struct{}),
	}
	go ms.run()
	return ms
}

func (ms *mouseSmoother) add(dx, dy float64) {
	now := time.Now()
	ms.mu.Lock()

	if !ms.lastArrival.IsZero() {
		sinceLastMs := float64(now.Sub(ms.lastArrival).Microseconds()) / 1000.0
		// 3ms'den kısa aralıkla gelen mesajlar aynı TCP/Wi-Fi paket patlamasındandır;
		// ortalamayı yapay olarak düşürmemesi için yalnızca gerçek patlamalar arası süreyi ölç.
		if sinceLastMs >= 3.0 {
			if !ms.lastBurstArrival.IsZero() {
				burstIv := float64(now.Sub(ms.lastBurstArrival).Microseconds()) / 1000.0
				if burstIv >= 4.0 && burstIv < 140.0 {
					if burstIv > 70.0 {
						burstIv = 70.0
					}
					diff := math.Abs(burstIv - ms.avgBurstMs)
					ms.avgJitterMs = ms.avgJitterMs*0.85 + diff*0.15
					ms.avgBurstMs = ms.avgBurstMs*0.82 + burstIv*0.18
				}
			}
			ms.lastBurstArrival = now
		}
	} else {
		ms.lastBurstArrival = now
	}
	ms.lastArrival = now

	ms.remX += dx
	ms.remY += dy

	// Oynatma ufku: ortalama geliş süresi + jitter payı (en az 28ms, en çok 75ms)
	horizonMs := ms.avgBurstMs + 1.8*ms.avgJitterMs + 6.0
	if horizonMs < 28.0 {
		horizonMs = 28.0
	} else if horizonMs > 75.0 {
		horizonMs = 75.0
	}

	ticks := horizonMs / smootherTickMs
	if ticks < 1.0 {
		ticks = 1.0
	}
	ms.velX = ms.remX / ticks
	ms.velY = ms.remY / ticks
	ms.mu.Unlock()

	select {
	case ms.wakeCh <- struct{}{}:
	default:
	}
}

func (ms *mouseSmoother) stop() {
	close(ms.stopCh)
}

func computeSmoothStep(vel, rem float64) float64 {
	absRem := math.Abs(rem)
	absVel := math.Abs(vel)
	if absRem < 0.001 {
		return 0
	}
	// Kalan mesafe 2 tick'in altına indiğinde aniden duvara çarpmamak için
	// yumuşak kuyruk sönümlemesi uygula (bir sonraki paket gecikirse duraksamayı gizler).
	softCap := absRem * 0.45
	stepMag := absVel
	if stepMag > softCap && absRem < absVel*2.2 {
		stepMag = math.Max(softCap, 0.25)
	}
	if stepMag > absRem {
		stepMag = absRem
	}
	if rem < 0 {
		return -stepMag
	}
	return stepMag
}

func (ms *mouseSmoother) run() {
	ticker := time.NewTicker(smootherTick)
	ticker.Stop()
	active := false

	setHighResTimer := func(enable bool) {
		if enable {
			procTimeBeginPeriod.Call(1)
		} else {
			procTimeEndPeriod.Call(1)
		}
	}

	defer func() {
		if active {
			setHighResTimer(false)
		}
	}()

	for {
		if !active {
			select {
			case <-ms.stopCh:
				return
			case <-ms.wakeCh:
				active = true
				setHighResTimer(true)
				ticker.Reset(smootherTick)
			}
		}

		select {
		case <-ms.stopCh:
			ticker.Stop()
			return
		case <-ms.wakeCh:
			// add() hızı güncelledi
		case <-ticker.C:
			ms.mu.Lock()
			if math.Abs(ms.remX) < 0.02 && math.Abs(ms.remY) < 0.02 {
				ms.fracX += ms.remX
				ms.fracY += ms.remY
				ms.remX, ms.remY = 0, 0
				if time.Since(ms.lastArrival) > smootherIdleAfter {
					ix := int32(math.Round(ms.fracX))
					iy := int32(math.Round(ms.fracY))
					ms.fracX, ms.fracY = 0, 0
					ms.mu.Unlock()
					if ix != 0 || iy != 0 {
						mouseEvent(MOUSEEVENTF_MOVE, ix, iy, 0)
					}
					ticker.Stop()
					setHighResTimer(false)
					active = false
					continue
				}
				ms.mu.Unlock()
				continue
			}

			stepX := computeSmoothStep(ms.velX, ms.remX)
			stepY := computeSmoothStep(ms.velY, ms.remY)
			ms.remX -= stepX
			ms.remY -= stepY

			ms.fracX += stepX
			ms.fracY += stepY
			ix := int32(math.Trunc(ms.fracX))
			iy := int32(math.Trunc(ms.fracY))
			ms.fracX -= float64(ix)
			ms.fracY -= float64(iy)
			ms.mu.Unlock()

			if ix != 0 || iy != 0 {
				mouseEvent(MOUSEEVENTF_MOVE, ix, iy, 0)
			}
		}
	}
}

func newKeyInput(vk uint16, flags uint32) INPUT {
	var in INPUT
	in.Type = INPUT_KEYBOARD
	ki := (*KEYBDINPUT)(unsafe.Pointer(&in.Data[0]))
	ki.Vk = vk
	ki.Flags = flags
	return in
}

func sendKey(vk uint16) {
	inputs := []INPUT{
		newKeyInput(vk, 0),
		newKeyInput(vk, KEYEVENTF_KEYUP),
	}
	procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), uintptr(unsafe.Sizeof(inputs[0])))
}

func sendKeyCombo(modifiers []uint16, vk uint16) {
	inputs := make([]INPUT, 0, len(modifiers)*2+2)
	for _, mod := range modifiers {
		inputs = append(inputs, newKeyInput(mod, 0))
	}
	inputs = append(inputs, newKeyInput(vk, 0), newKeyInput(vk, KEYEVENTF_KEYUP))
	for i := len(modifiers) - 1; i >= 0; i-- {
		inputs = append(inputs, newKeyInput(modifiers[i], KEYEVENTF_KEYUP))
	}
	procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), uintptr(unsafe.Sizeof(inputs[0])))
}

var namedVKMap = map[string]uint16{
	"ENTER":     VK_RETURN,
	"RETURN":    VK_RETURN,
	"TAB":       VK_TAB,
	"ESC":       VK_ESCAPE,
	"ESCAPE":    VK_ESCAPE,
	"DEL":       VK_DELETE,
	"DELETE":    VK_DELETE,
	"BACKSPACE": VK_BACK,
	"BS":        VK_BACK,
	"SPACE":     VK_SPACE,
	"LEFT":      VK_LEFT,
	"RIGHT":     VK_RIGHT,
	"UP":        VK_UP,
	"DOWN":      VK_DOWN,
	"HOME":      VK_HOME,
	"END":       VK_END,
	"PGUP":      VK_PRIOR,
	"PGDN":      VK_NEXT,
	"`":         VK_OEM_3,
}

func sendKeysString(s string) {
	var mods []uint16
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case '^':
			mods = append(mods, VK_CONTROL)
			continue
		case '%':
			mods = append(mods, VK_MENU)
			continue
		case '+':
			mods = append(mods, VK_SHIFT)
			continue
		case '{':
			end := strings.IndexByte(s[i+1:], '}')
			if end != -1 {
				token := strings.ToUpper(s[i+1 : i+1+end])
				i += end + 1
				var vk uint16
				if v, ok := namedVKMap[token]; ok {
					vk = v
				} else if strings.HasPrefix(token, "F") && len(token) >= 2 {
					if fn, err := strconv.Atoi(token[1:]); err == nil && fn >= 1 && fn <= 12 {
						vk = VK_F1 + uint16(fn-1)
					}
				}
				if vk != 0 {
					sendKeyCombo(mods, vk)
				}
				mods = nil
				continue
			}
		}

		var vk uint16
		switch {
		case ch >= 'a' && ch <= 'z':
			vk = uint16(ch - 'a' + 'A')
		case ch >= 'A' && ch <= 'Z':
			if len(mods) == 0 {
				mods = append(mods, VK_SHIFT)
			}
			vk = uint16(ch)
		case ch >= '0' && ch <= '9':
			vk = uint16(ch)
		case ch == ' ':
			vk = VK_SPACE
		}

		if vk != 0 {
			sendKeyCombo(mods, vk)
		} else if len(mods) == 0 {
			typeString(string(ch))
		}
		mods = nil
	}
}

func typeString(text string) {
	utf16Text := syscall.StringToUTF16(text)
	for i := 0; i < len(utf16Text)-1; i++ {
		char := utf16Text[i]

		// Key Down
		var inputDown INPUT
		inputDown.Type = INPUT_KEYBOARD
		kiDown := (*KEYBDINPUT)(unsafe.Pointer(&inputDown.Data[0]))
		kiDown.Scan = char
		kiDown.Flags = KEYEVENTF_UNICODE

		// Key Up
		var inputUp INPUT
		inputUp.Type = INPUT_KEYBOARD
		kiUp := (*KEYBDINPUT)(unsafe.Pointer(&inputUp.Data[0]))
		kiUp.Scan = char
		kiUp.Flags = KEYEVENTF_UNICODE | KEYEVENTF_KEYUP

		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputDown)), uintptr(unsafe.Sizeof(inputDown)))
		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputUp)), uintptr(unsafe.Sizeof(inputUp)))
	}
}

func speak(text string) {
	text = strings.ReplaceAll(text, "\"", "'")
	psCommand := fmt.Sprintf(`
		$text = "%s"
		$url = "https://translate.google.com/translate_tts?ie=UTF-8&q=" + [uri]::EscapeDataString($text) + "&tl=tr&client=tw-ob"
		$file = "$env:TEMP\deskpanel_voice.mp3"
		Invoke-WebRequest -Uri $url -OutFile $file -ErrorAction SilentlyContinue
		Start-Sleep -Milliseconds 100
		Add-Type -AssemblyName presentationCore
		$player = New-Object System.Windows.Media.MediaPlayer
		$player.Open($file)

		while ($player.Status -eq "Loading") { Start-Sleep -Milliseconds 100 }
		
		$player.Play()
		$player.Pause()
		$player.Position = New-Object System.TimeSpan(0,0,0,0,0)
		Start-Sleep -Milliseconds 600
		
		$player.Play()
		
		while ($player.Position -lt $player.NaturalDuration.TimeSpan) {
			Start-Sleep -Milliseconds 100
		}
		Start-Sleep -Milliseconds 200
	`, text)

	exec.Command("powershell", "-Command", psCommand).Start()
}

type WindowInfo struct {
	Handle uintptr `json:"id"`
	Title  string  `json:"title"`
	X      int32   `json:"x"`
	Y      int32   `json:"y"`
	Width  int32   `json:"width"`
	Height int32   `json:"height"`
}

type Stats struct {
	CPU         string `json:"cpu"`
	RAM         string `json:"ram"`
	Media       string `json:"media"`
	ActiveApp   string `json:"activeApp"`
	ActiveTitle string `json:"activeTitle"`
}

var (
	enumWindowsMu     sync.Mutex
	enumWindowsResult []WindowInfo
	enumWindowsCB     = syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		visible, _, _ := procIsWindowVisible.Call(hwnd)
		if visible != 0 {
			var cloaked int32
			procDwmGetWindowAttribute.Call(hwnd, DWMWA_CLOAKED, uintptr(unsafe.Pointer(&cloaked)), 4)
			if cloaked != 0 {
				return 1
			}

			owner, _, _ := procGetWindow.Call(hwnd, GW_OWNER)
			if owner != 0 {
				return 1
			}

			index := int32(GWL_EXSTYLE)
			exStyle, _, _ := procGetWindowLongW.Call(hwnd, uintptr(index))
			if int32(exStyle)&WS_EX_TOOLWINDOW != 0 {
				return 1
			}

			var rect win.RECT
			procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))

			title := make([]uint16, 256)
			procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), 256)
			tStr := syscall.UTF16ToString(title)

			if tStr != "" &&
				tStr != "Program Manager" &&
				tStr != "Start" &&
				tStr != "Task View" &&
				tStr != "Windows Shell Experience Host" &&
				tStr != "Windows Giriş Deneyimi" &&
				!strings.Contains(tStr, "NVIDIA GeForce Overlay") {
				enumWindowsResult = append(enumWindowsResult, WindowInfo{
					Handle: hwnd,
					Title:  tStr,
					X:      rect.Left,
					Y:      rect.Top,
					Width:  rect.Right - rect.Left,
					Height: rect.Bottom - rect.Top,
				})
			}
		}
		return 1
	})
)

func getWindows() []WindowInfo {
	enumWindowsMu.Lock()
	defer enumWindowsMu.Unlock()

	enumWindowsResult = nil
	procEnumWindows.Call(enumWindowsCB, 0)
	windows := enumWindowsResult
	enumWindowsResult = nil
	return windows
}

func getForegroundWindowInfo() (string, string) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "Unknown", "Unknown"
	}

	// 1. Get Process Name
	var processID uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&processID)))

	hProcess, _, _ := procOpenProcess.Call(uintptr(0x0400|0x0010), 0, uintptr(processID))
	defer procCloseHandle.Call(hProcess)

	var name [256]uint16
	n, _, _ := procGetModuleBaseNameW.Call(hProcess, 0, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))

	processName := "Unknown"
	if n > 0 {
		processName = strings.ToLower(syscall.UTF16ToString(name[:n]))
	}

	// 2. Get Window Title
	var title [512]uint16
	tLen, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))

	windowTitle := ""
	if tLen > 0 {
		windowTitle = syscall.UTF16ToString(title[:tLen])
	}

	return processName, windowTitle
}

func getFocusedProcessName() string {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "desktop"
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return "system"
	}

	// PROCESS_QUERY_INFORMATION (0x0400) | PROCESS_VM_READ (0x0010)
	hProcess, _, _ := procOpenProcess.Call(0x0400|0x0010, 0, uintptr(pid))
	if hProcess == 0 {
		return "unknown"
	}
	defer procCloseHandle.Call(hProcess)

	name := make([]uint16, 256)
	procGetModuleBaseNameW.Call(hProcess, 0, uintptr(unsafe.Pointer(&name[0])), 256)
	return strings.ToLower(syscall.UTF16ToString(name))
}

var (
	authToken     string
	serverLocalIP = "127.0.0.1"

	authFailMu sync.Mutex
	authFails  = make(map[string]*authFailInfo)

	nonceMu    sync.Mutex
	usedNonces = make(map[string]int64)
)

type authFailInfo struct {
	count        int
	blockedUntil time.Time
}

func getAuthFilePath() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "auth.json"
	}
	return filepath.Join(cfgDir, "DeskPanel", "auth.json")
}

func getLegacyAuthFilePath() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cfgDir, "PCKontrol", "auth.json")
}

func loadOrCreateAuthToken() string {
	type authConfig struct {
		Token string `json:"token"`
	}

	authPath := getAuthFilePath()
	if data, err := os.ReadFile(authPath); err == nil {
		var cfg authConfig
		if json.Unmarshal(data, &cfg) == nil && len(cfg.Token) >= 32 {
			return cfg.Token
		}
	}

	if legacyPath := getLegacyAuthFilePath(); legacyPath != "" {
		if data, err := os.ReadFile(legacyPath); err == nil {
			var cfg authConfig
			if json.Unmarshal(data, &cfg) == nil && len(cfg.Token) >= 32 {
				if dir := filepath.Dir(authPath); dir != "." {
					_ = os.MkdirAll(dir, 0700)
				}
				_ = os.WriteFile(authPath, data, 0600)
				return cfg.Token
			}
		}
	}

	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatal("Failed to generate auth token:", err)
	}
	token := hex.EncodeToString(b)

	if dir := filepath.Dir(authPath); dir != "." {
		_ = os.MkdirAll(dir, 0700)
	}
	if data, err := json.MarshalIndent(authConfig{Token: token}, "", "  "); err == nil {
		_ = os.WriteFile(authPath, data, 0600)
	}
	return token
}

func extractClientIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

func verifyHmacRequest(tsStr, nonce, sigHex string) bool {
	if tsStr == "" || nonce == "" || sigHex == "" {
		return false
	}
	tsMs, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return false
	}
	nowMs := time.Now().UnixMilli()
	diff := nowMs - tsMs
	if diff < 0 {
		diff = -diff
	}
	if diff > 60_000 {
		return false
	}

	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(authToken))
	mac.Write([]byte(tsStr + ":" + nonce))
	expected := mac.Sum(nil)
	if !hmac.Equal(sigBytes, expected) {
		return false
	}

	nonceMu.Lock()
	defer nonceMu.Unlock()
	if _, seen := usedNonces[nonce]; seen {
		return false
	}
	if len(usedNonces) > 500 {
		cutoff := nowMs - 60_000
		for k, exp := range usedNonces {
			if exp < cutoff {
				delete(usedNonces, k)
			}
		}
	}
	usedNonces[nonce] = nowMs
	return true
}

func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := extractClientIP(r.RemoteAddr)
		now := time.Now()

		authFailMu.Lock()
		info, exists := authFails[ip]
		if exists && now.Before(info.blockedUntil) {
			authFailMu.Unlock()
			http.Error(w, "Too many failed auth attempts", http.StatusTooManyRequests)
			return
		}
		authFailMu.Unlock()

		tsStr := r.Header.Get("X-Auth-Timestamp")
		nonce := r.Header.Get("X-Auth-Nonce")
		sigHex := r.Header.Get("X-Auth-Signature")
		if tsStr == "" {
			tsStr = r.URL.Query().Get("ts")
			nonce = r.URL.Query().Get("nonce")
			sigHex = r.URL.Query().Get("sig")
		}

		authorized := verifyHmacRequest(tsStr, nonce, sigHex)
		if !authorized {
			provided := ""
			if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
				provided = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
			} else if xToken := r.Header.Get("X-Auth-Token"); xToken != "" {
				provided = strings.TrimSpace(xToken)
			} else if qToken := r.URL.Query().Get("token"); qToken != "" {
				provided = strings.TrimSpace(qToken)
			}
			authorized = provided != "" && subtle.ConstantTimeCompare([]byte(provided), []byte(authToken)) == 1
		}

		if !authorized {
			authFailMu.Lock()
			if info == nil {
				info = &authFailInfo{}
				authFails[ip] = info
			}
			info.count++
			if info.count >= 10 {
				info.blockedUntil = now.Add(1 * time.Minute)
				info.count = 0
			}
			authFailMu.Unlock()

			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		if exists {
			authFailMu.Lock()
			delete(authFails, ip)
			authFailMu.Unlock()
		}

		next.ServeHTTP(w, r)
	})
}

func isAllowedOrigin(origin string) bool {
	if origin == "" {
		// Native mobile apps (React Native) and non-browser clients do not send Origin
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || (serverLocalIP != "" && host == serverLocalIP)
}

func derivePayloadKeys() (encKey, macKey [32]byte) {
	encKey = sha256.Sum256([]byte("enc:" + authToken))
	macKey = sha256.Sum256([]byte("mac:" + authToken))
	return
}

func encryptPayloadBytes(plain []byte) ([]byte, error) {
	encKey, macKey := derivePayloadKeys()
	block, err := aes.NewCipher(encKey[:])
	if err != nil {
		return nil, err
	}
	iv := make([]byte, 16)
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	ciphertext := make([]byte, len(plain))
	cipher.NewCTR(block, iv).XORKeyStream(ciphertext, plain)

	ivAndCipher := make([]byte, 16+len(ciphertext))
	copy(ivAndCipher[:16], iv)
	copy(ivAndCipher[16:], ciphertext)

	mac := hmac.New(sha256.New, macKey[:])
	mac.Write(ivAndCipher)
	tag := mac.Sum(nil)

	return append(ivAndCipher, tag...), nil
}

func decryptPayloadBytes(envelope []byte) ([]byte, error) {
	if len(envelope) < 48 {
		return nil, fmt.Errorf("invalid encrypted payload")
	}
	encKey, macKey := derivePayloadKeys()
	ivAndCipher := envelope[:len(envelope)-32]
	tag := envelope[len(envelope)-32:]

	mac := hmac.New(sha256.New, macKey[:])
	mac.Write(ivAndCipher)
	if !hmac.Equal(tag, mac.Sum(nil)) {
		return nil, fmt.Errorf("payload authentication failed")
	}

	block, err := aes.NewCipher(encKey[:])
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ivAndCipher)-16)
	cipher.NewCTR(block, ivAndCipher[:16]).XORKeyStream(plain, ivAndCipher[16:])
	return plain, nil
}

type encryptedResponseWriter struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func (w *encryptedResponseWriter) Header() http.Header { return w.header }
func (w *encryptedResponseWriter) WriteHeader(code int) {
	w.status = code
}
func (w *encryptedResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.buf.Write(p)
}

func encryptionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Encrypted") != "1" || r.Header.Get("Upgrade") != "" {
			next.ServeHTTP(w, r)
			return
		}

		if encQuery := r.URL.Query().Get("enc"); encQuery != "" {
			envBytes, err := base64.StdEncoding.DecodeString(encQuery)
			if err != nil {
				http.Error(w, "Invalid encrypted query", http.StatusBadRequest)
				return
			}
			plainBytes, err := decryptPayloadBytes(envBytes)
			if err != nil {
				http.Error(w, "Invalid encrypted query", http.StatusBadRequest)
				return
			}
			var params map[string]string
			if err := json.Unmarshal(plainBytes, &params); err != nil {
				http.Error(w, "Invalid query JSON", http.StatusBadRequest)
				return
			}
			q := url.Values{}
			for k, v := range params {
				q.Set(k, v)
			}
			r.URL.RawQuery = q.Encode()
		}

		if r.Method == "POST" && strings.Contains(r.Header.Get("Content-Type"), "application/json") {
			bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
			if err != nil {
				http.Error(w, "Failed to read body", http.StatusBadRequest)
				return
			}
			var env struct {
				Enc string `json:"enc"`
			}
			if err := json.Unmarshal(bodyBytes, &env); err != nil || env.Enc == "" {
				http.Error(w, "Invalid encrypted body", http.StatusBadRequest)
				return
			}
			envBytes, err := base64.StdEncoding.DecodeString(env.Enc)
			if err != nil {
				http.Error(w, "Invalid encrypted body", http.StatusBadRequest)
				return
			}
			plainBytes, err := decryptPayloadBytes(envBytes)
			if err != nil {
				http.Error(w, "Invalid encrypted body", http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(plainBytes))
			r.ContentLength = int64(len(plainBytes))
		}

		// For /download: encrypt file body only when X-Encrypt-Body: 1 is requested;
		// otherwise stream directly via http.ServeFile to avoid buffering huge files in RAM.
		if r.URL.Path == "/download" && r.Header.Get("X-Encrypt-Body") != "1" {
			next.ServeHTTP(w, r)
			return
		}

		ew := &encryptedResponseWriter{header: make(http.Header)}
		next.ServeHTTP(ew, r)

		status := ew.status
		if status == 0 {
			status = http.StatusOK
		}
		for k, vals := range ew.header {
			if strings.EqualFold(k, "Content-Length") || strings.EqualFold(k, "Content-Type") {
				continue
			}
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}

		if r.URL.Path == "/download" && status == http.StatusOK {
			encBytes, err := encryptPayloadBytes(ew.buf.Bytes())
			if err != nil {
				http.Error(w, "Encryption failed", http.StatusInternalServerError)
				return
			}
			w.Header().Set("X-Encrypted", "1")
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", strconv.Itoa(len(encBytes)))
			w.WriteHeader(status)
			w.Write(encBytes)
			return
		}

		encBytes, err := encryptPayloadBytes(ew.buf.Bytes())
		if err != nil {
			http.Error(w, "Encryption failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Encrypted", "1")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{
			"enc": base64.StdEncoding.EncodeToString(encBytes),
		})
	})
}

// CORS Middleware to restrict browser origins while allowing native mobile clients
func enableCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !isAllowedOrigin(origin) {
				http.Error(w, "Origin not allowed", http.StatusForbidden)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Auth-Token, X-Auth-Timestamp, X-Auth-Nonce, X-Auth-Signature, X-Encrypted, X-Encrypt-Body")
			w.Header().Set("Access-Control-Expose-Headers", "X-Encrypted, X-List-Truncated, X-Total-Count")
		}

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// Helper to run powershell commands with timeout
func runPowerShell(command string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	exec.CommandContext(ctx, "powershell", "-Command", command).Run()
}

func volumeUp() {
	sendKey(VK_VOLUME_UP)
}

func volumeDown() {
	sendKey(VK_VOLUME_DOWN)
}

func muteVolume() {
	sendKey(VK_VOLUME_MUTE)
}

func mediaPlayPause() {
	sendKey(VK_MEDIA_PLAY_PAUSE)
}

func mediaNext() {
	sendKey(VK_MEDIA_NEXT_TRACK)
}

func mediaPrev() {
	sendKey(VK_MEDIA_PREV_TRACK)
}

func openUrl(url string) {
	exec.Command("cmd", "/C", "start", url).Run()
}

// Helper to run powershell and get output with timeout
func runPowerShellWithOutput(command string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "powershell", "-Command", command)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out) + "\n[Hata: Komut zaman aşımına uğradı (20s limit)]", ctx.Err()
	}
	return string(out), err
}

func setVolumeAbsolute(level float32) error {
	psCommand := fmt.Sprintf(`
		$code = @"
		using System;
		using System.Runtime.InteropServices;
		[Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
		interface IAudioEndpointVolume {
			int f1(); int f2(); int f3(); int f4();
			int SetMasterVolumeLevelScalar(float fLevel, Guid pguidEventContext);
		}
		[Guid("D6660639-8265-4514-B690-72147CC0E1BD"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
		interface IMMDevice { int Activate(ref Guid id, int clsCtx, IntPtr p, [MarshalAs(UnmanagedType.IUnknown)] out object ptr); }
		[Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
		interface IMMDeviceEnumerator { int f1(); int GetDefaultAudioEndpoint(int flow, int role, out IMMDevice dev); }
		[ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")] class MMDE {}
		public class Vol {
			public static void Set(float v) {
				try {
					var e = (IMMDeviceEnumerator)new MMDE();
					e.GetDefaultAudioEndpoint(0, 1, out var d);
					d.Activate(new Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), 1, IntPtr.Zero, out var o);
					((IAudioEndpointVolume)o).SetMasterVolumeLevelScalar(v / 100f, Guid.Empty);
				} catch {}
			}
		}
"@
		if (-not ([System.Management.Automation.PSTypeName]"Vol").Type) {
			Add-Type -TypeDefinition $code -ErrorAction SilentlyContinue
		}
		[Vol]::Set(%f)
	`, level)

	return exec.Command("powershell", "-Command", psCommand).Run()
}

var volumeChan = make(chan int, 1)

func volumeWorker() {
	for vol := range volumeChan {
		for len(volumeChan) > 0 {
			vol = <-volumeChan
		}
		setVolumeAbsolute(float32(vol))
	}
}

func initCpuName() {
	out, err := exec.Command("reg", "query", "HKLM\\HARDWARE\\DESCRIPTION\\System\\CentralProcessor\\0", "/v", "ProcessorNameString").Output()
	if err == nil {
		lines := strings.Split(string(out), "\n")
		for _, line := range lines {
			if strings.Contains(line, "ProcessorNameString") {
				parts := strings.Split(line, "REG_SZ")
				if len(parts) >= 2 {
					cachedCpuName = strings.TrimSpace(parts[1])
					return
				}
			}
		}
	}
	cachedCpuName = "CPU"
}

func fileTimeToUint64(ft FILETIME) uint64 {
	return (uint64(ft.HighDateTime) << 32) | uint64(ft.LowDateTime)
}

func getSystemTimes() (idle, kernel, user uint64, ok bool) {
	var idleFt, kernelFt, userFt FILETIME
	r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idleFt)),
		uintptr(unsafe.Pointer(&kernelFt)),
		uintptr(unsafe.Pointer(&userFt)),
	)
	if r1 == 0 {
		return 0, 0, 0, false
	}
	return fileTimeToUint64(idleFt), fileTimeToUint64(kernelFt), fileTimeToUint64(userFt), true
}

func cpuWorker() {
	prevIdle, prevKernel, prevUser, ok := getSystemTimes()
	if !ok {
		return
	}
	for {
		time.Sleep(1 * time.Second)
		curIdle, curKernel, curUser, ok := getSystemTimes()
		if !ok {
			continue
		}
		idleDelta := curIdle - prevIdle
		kernelDelta := curKernel - prevKernel
		userDelta := curUser - prevUser

		total := kernelDelta + userDelta
		if total > 0 {
			busy := total - idleDelta
			pct := float64(busy) * 100.0 / float64(total)
			if pct < 0 {
				pct = 0
			} else if pct > 100 {
				pct = 100
			}
			statsMutex.Lock()
			currentCpuLoad = fmt.Sprintf("%.1f", pct)
			statsMutex.Unlock()
		}

		prevIdle = curIdle
		prevKernel = curKernel
		prevUser = curUser
	}
}

func initFallbackGpuName() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command",
		"$g = Get-CimInstance Win32_VideoController | Where-Object { $_.Name -notmatch 'Basic Display|Virtual' } | Select-Object -First 1 -ExpandProperty Name; if (-not $g) { $g = Get-CimInstance Win32_VideoController | Select-Object -First 1 -ExpandProperty Name }; $g",
	).Output()
	if err == nil {
		name := strings.TrimSpace(string(out))
		if name != "" {
			return name
		}
	}
	return "GPU"
}

func getGenericGpuUsage() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "typeperf", "-sc", "1", `\GPU Engine(*engtype_3D)\Utilization Percentage`).Output()
	if err != nil {
		return "0", false
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "\"(") || strings.Contains(line, "PDH-CSV") || strings.Contains(line, "The command completed") {
			continue
		}
		cols := strings.Split(line, ",")
		if len(cols) < 2 {
			continue
		}
		var sum float64
		for _, col := range cols[1:] {
			valStr := strings.Trim(strings.TrimSpace(col), "\"")
			if v, pErr := strconv.ParseFloat(valStr, 64); pErr == nil && v > 0 {
				sum += v
			}
		}
		if sum > 100 {
			sum = 100
		}
		return fmt.Sprintf("%.0f", sum), true
	}
	return "0", false
}

func getGenericGpuTemp() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command",
		"foreach ($ns in @('root\\LibreHardwareMonitor','root\\OpenHardwareMonitor')) { $s = Get-CimInstance -Namespace $ns -ClassName Sensor -ErrorAction SilentlyContinue | Where-Object { $_.SensorType -eq 'Temperature' -and $_.Name -match 'GPU' } | Select-Object -First 1 -ExpandProperty Value; if ($s) { [math]::Round($s); break } }",
	).Output()
	if err == nil {
		val := strings.TrimSpace(string(out))
		if val != "" {
			if _, pErr := strconv.Atoi(val); pErr == nil {
				return val, true
			}
		}
	}
	return "", false
}

func gpuWorker() {
	hasNvidia := true
	fallbackNameLoaded := false
	hasSensorTemp := true

	for {
		if hasNvidia {
			out, err := exec.Command("nvidia-smi", "--query-gpu=name,temperature.gpu,utilization.gpu", "--format=csv,noheader,nounits").Output()
			if err == nil && len(out) > 0 {
				parts := strings.Split(strings.TrimSpace(string(out)), ",")
				if len(parts) >= 3 {
					statsMutex.Lock()
					cachedGpuName = strings.TrimSpace(parts[0])
					cachedGpuTemp = strings.TrimSpace(parts[1])
					cachedGpuUse = strings.TrimSpace(parts[2])
					statsMutex.Unlock()
				}
				time.Sleep(3 * time.Second)
				continue
			}
			hasNvidia = false
		}

		// Generic fallback for AMD / Intel GPUs via Windows WMI & GPU Engine counters
		if !fallbackNameLoaded {
			name := initFallbackGpuName()
			statsMutex.Lock()
			cachedGpuName = name
			statsMutex.Unlock()
			fallbackNameLoaded = true
		}

		if useStr, ok := getGenericGpuUsage(); ok {
			statsMutex.Lock()
			cachedGpuUse = useStr
			statsMutex.Unlock()
		}

		if hasSensorTemp {
			if tempStr, ok := getGenericGpuTemp(); ok {
				statsMutex.Lock()
				cachedGpuTemp = tempStr
				statsMutex.Unlock()
			} else {
				hasSensorTemp = false
			}
		}

		time.Sleep(3 * time.Second)
	}
}

type SYSTEM_POWER_STATUS struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

func getBatteryStats() (hasBattery string, percent string, charging string) {
	var sps SYSTEM_POWER_STATUS
	r1, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&sps)))
	if r1 == 0 || (sps.BatteryFlag&128) != 0 || sps.BatteryLifePercent > 100 {
		return "false", "0", "false"
	}
	isCharging := sps.ACLineStatus == 1 || (sps.BatteryFlag&8) != 0
	chargingStr := "false"
	if isCharging {
		chargingStr = "true"
	}
	return "true", strconv.Itoa(int(sps.BatteryLifePercent)), chargingStr
}

func getMemoryStats() (ramPercent string, ramTot string, ramUse string) {
	var mem MEMORYSTATUSEX
	mem.Length = uint32(unsafe.Sizeof(mem))
	r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&mem)))
	if r1 == 0 {
		return "0", "0", "0"
	}
	usedPhys := mem.TotalPhys - mem.AvailPhys
	ramPercent = fmt.Sprintf("%.1f", float64(usedPhys)*100.0/float64(mem.TotalPhys))
	ramTot = fmt.Sprintf("%.1f", float64(mem.TotalPhys)/(1024*1024*1024))
	ramUse = fmt.Sprintf("%.1f", float64(usedPhys)/(1024*1024*1024))
	return ramPercent, ramTot, ramUse
}

var (
	enumMediaMu     sync.Mutex
	enumMediaResult string
	enumMediaCB     = syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}

		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 {
			return 1
		}

		hProcess, _, _ := procOpenProcess.Call(uintptr(0x0400|0x0010), 0, uintptr(pid))
		if hProcess == 0 {
			return 1
		}
		defer procCloseHandle.Call(hProcess)

		var name [256]uint16
		n, _, _ := procGetModuleBaseNameW.Call(hProcess, 0, uintptr(unsafe.Pointer(&name[0])), 256)
		pName := ""
		if n > 0 {
			pName = strings.ToLower(syscall.UTF16ToString(name[:n]))
		}

		var title [512]uint16
		tLen, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), 512)
		if tLen == 0 {
			return 1
		}
		tStr := syscall.UTF16ToString(title[:tLen])

		if pName == "spotify.exe" {
			if tStr != "" && tStr != "Spotify" && tStr != "Spotify Free" && tStr != "Spotify Premium" && tStr != "Default IME" && tStr != "MSCTFIME UI" {
				enumMediaResult = tStr
				return 0 // stop enumeration
			}
		}

		if strings.HasSuffix(pName, "chrome.exe") || strings.HasSuffix(pName, "msedge.exe") || strings.HasSuffix(pName, "firefox.exe") || strings.HasSuffix(pName, "brave.exe") || strings.HasSuffix(pName, "opera.exe") {
			if strings.Contains(tStr, " - YouTube") {
				enumMediaResult = strings.ReplaceAll(tStr, " - YouTube", "")
				return 0
			}
			if strings.Contains(tStr, " - Spotify") {
				enumMediaResult = strings.ReplaceAll(tStr, " - Spotify", "")
				return 0
			}
		}

		return 1
	})
)

func isAudioPlaying() bool {
	type comGUID struct {
		Data1 uint32
		Data2 uint16
		Data3 uint16
		Data4 [8]byte
	}
	type comObj struct {
		lpVtbl *[8]uintptr
	}

	clsidMMDE := comGUID{0xBCDE0395, 0xE52F, 0x467C, [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidMMDE := comGUID{0xA95664D2, 0x9614, 0x4F35, [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidMeter := comGUID{0xC02216F6, 0x8C67, 0x4B5B, [8]byte{0x9D, 0x00, 0xD0, 0x08, 0xE7, 0x3E, 0x00, 0x64}}

	hr, _, _ := procCoInitializeEx.Call(0, 0x2) // COINIT_APARTMENTTHREADED
	if hr == 0 || hr == 1 {
		defer procCoUninitialize.Call()
	}

	var pEnumerator *comObj
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidMMDE)),
		0,
		0x17, // CLSCTX_ALL
		uintptr(unsafe.Pointer(&iidMMDE)),
		uintptr(unsafe.Pointer(&pEnumerator)),
	)
	if hr != 0 || pEnumerator == nil {
		return false
	}
	defer syscall.SyscallN(pEnumerator.lpVtbl[2], uintptr(unsafe.Pointer(pEnumerator))) // Release

	var pDevice *comObj
	hr, _, _ = syscall.SyscallN(pEnumerator.lpVtbl[4], uintptr(unsafe.Pointer(pEnumerator)), 0, 1, uintptr(unsafe.Pointer(&pDevice))) // GetDefaultAudioEndpoint(eRender, eMultimedia)
	if hr != 0 || pDevice == nil {
		return false
	}
	defer syscall.SyscallN(pDevice.lpVtbl[2], uintptr(unsafe.Pointer(pDevice))) // Release

	var pMeter *comObj
	hr, _, _ = syscall.SyscallN(pDevice.lpVtbl[3], uintptr(unsafe.Pointer(pDevice)), uintptr(unsafe.Pointer(&iidMeter)), 0x17, 0, uintptr(unsafe.Pointer(&pMeter))) // Activate
	if hr != 0 || pMeter == nil {
		return false
	}
	defer syscall.SyscallN(pMeter.lpVtbl[2], uintptr(unsafe.Pointer(pMeter))) // Release

	var peak float32
	hr, _, _ = syscall.SyscallN(pMeter.lpVtbl[3], uintptr(unsafe.Pointer(pMeter)), uintptr(unsafe.Pointer(&peak))) // GetPeakValue
	if hr != 0 {
		return false
	}
	return peak > 0.001
}

func getMediaInfo() string {
	enumMediaMu.Lock()
	defer enumMediaMu.Unlock()

	enumMediaResult = ""
	procEnumWindows.Call(enumMediaCB, 0)
	return enumMediaResult
}

func main() {
	if !ensureSingleInstance() {
		return
	}
	initEarlyConsole()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigChan
		removeTrayIcon()
		os.Exit(0)
	}()

	port := "9090"
	mux := http.NewServeMux()

	initCpuName()
	go cpuWorker()
	go gpuWorker()
	go volumeWorker()

	mux.HandleFunc("/set-clipboard", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var reqBody struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}

		encoded := base64.StdEncoding.EncodeToString([]byte(reqBody.Text))
		psCmd := fmt.Sprintf("[System.Text.Encoding]::UTF8.GetString([System.Convert]::FromBase64String('%s')) | Set-Clipboard", encoded)
		exec.Command("powershell", "-Command", psCmd).Run()

		fmt.Fprint(w, "Copied to clipboard")
	})

	mux.HandleFunc("/windows", func(w http.ResponseWriter, r *http.Request) {
		windows := getWindows()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(windows)
	})

	mux.HandleFunc("/move-window", func(w http.ResponseWriter, r *http.Request) {
		idStr := r.URL.Query().Get("id")
		xStr := r.URL.Query().Get("x")
		yStr := r.URL.Query().Get("y")

		id, _ := strconv.ParseUint(idStr, 10, 64)
		x, _ := strconv.ParseInt(xStr, 10, 32)
		y, _ := strconv.ParseInt(yStr, 10, 32)

		// SWP_NOSIZE = 0x0001 (Don't change size)
		// SWP_NOZORDER = 0x0004
		procSetWindowPos.Call(uintptr(id), 0, uintptr(int32(x)), uintptr(int32(y)), 0, 0, 0x0001|0x0004)
		fmt.Fprint(w, "Moved")
	})

	mux.HandleFunc("/close-window-by-handle", func(w http.ResponseWriter, r *http.Request) {
		idStr := r.URL.Query().Get("id")
		id, _ := strconv.ParseUint(idStr, 10, 64)
		procPostMessageW.Call(uintptr(id), WM_CLOSE, 0, 0)
		fmt.Fprint(w, "Close command sent")
	})

	mux.HandleFunc("/screen-info", func(w http.ResponseWriter, r *http.Request) {
		w1, _, _ := procGetSystemMetrics.Call(0) // SM_CXSCREEN
		h1, _, _ := procGetSystemMetrics.Call(1) // SM_CYSCREEN
		json.NewEncoder(w).Encode(map[string]int{"width": int(w1), "height": int(h1)})
	})

	mux.HandleFunc("/run-command", func(w http.ResponseWriter, r *http.Request) {
		command := r.URL.Query().Get("cmd")
		if command == "" {
			http.Error(w, "Command is empty", http.StatusBadRequest)
			return
		}

		output, err := runPowerShellWithOutput(command)
		if err != nil {
			if err == context.DeadlineExceeded {
				w.WriteHeader(http.StatusGatewayTimeout)
			} else {
				w.WriteHeader(http.StatusInternalServerError)
			}
			fmt.Fprint(w, output)
			return
		}

		fmt.Fprint(w, output)
	})

	mux.HandleFunc("/screenshot", func(w http.ResponseWriter, r *http.Request) {
		img, err := screenshot.CaptureDisplay(0)
		if err != nil {
			http.Error(w, "Screenshot error: "+err.Error(), http.StatusInternalServerError)
			return
		}

		quality := 75
		if qStr := r.URL.Query().Get("quality"); qStr != "" {
			if qVal, qErr := strconv.Atoi(qStr); qErr == nil && qVal >= 30 && qVal <= 95 {
				quality = qVal
			}
		}

		var buf bytes.Buffer
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
		if err != nil {
			http.Error(w, "Encode error: "+err.Error(), http.StatusInternalServerError)
			return
		}

		encoded := base64.StdEncoding.EncodeToString(buf.Bytes())

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"image": encoded,
			"mime":  "image/jpeg",
		})
	})

	mux.HandleFunc("/vol-up", func(w http.ResponseWriter, r *http.Request) {
		volumeUp()
		fmt.Fprint(w, "Volume increased")
	})

	mux.HandleFunc("/vol-down", func(w http.ResponseWriter, r *http.Request) {
		volumeDown()
		fmt.Fprint(w, "Volume decreased")
	})

	mux.HandleFunc("/mute", func(w http.ResponseWriter, r *http.Request) {
		muteVolume()
		fmt.Fprint(w, "Volume muted")
	})

	mux.HandleFunc("/set-volume", func(w http.ResponseWriter, r *http.Request) {
		volStr := r.URL.Query().Get("level")
		vol, err := strconv.Atoi(volStr)
		if err != nil || vol < 0 || vol > 100 {
			http.Error(w, "Invalid volume level", http.StatusBadRequest)
			return
		}

		select {
		case volumeChan <- vol:
		default:
			<-volumeChan
			volumeChan <- vol
		}
		fmt.Fprint(w, "OK")
	})

	mux.HandleFunc("/play-pause", func(w http.ResponseWriter, r *http.Request) {
		mediaPlayPause()
		fmt.Fprint(w, "Play/Pause")
	})

	mux.HandleFunc("/prev", func(w http.ResponseWriter, r *http.Request) {
		mediaPrev()
		fmt.Fprint(w, "Previous track")
	})

	mux.HandleFunc("/next", func(w http.ResponseWriter, r *http.Request) {
		mediaNext()
		fmt.Fprint(w, "Next track")
	})

	mux.HandleFunc("/chrome-new-tab", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_CONTROL}, 'T')
		fmt.Fprint(w, "Chrome new tab")
	})

	mux.HandleFunc("/chrome-close-tab", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_CONTROL}, 'W')
		fmt.Fprint(w, "Chrome close tab")
	})

	mux.HandleFunc("/chrome-refresh", func(w http.ResponseWriter, r *http.Request) {
		sendKey(VK_F5)
		fmt.Fprint(w, "Chrome refresh")
	})

	mux.HandleFunc("/chrome-next-tab", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_CONTROL}, VK_TAB)
		fmt.Fprint(w, "Chrome next tab")
	})

	mux.HandleFunc("/chrome-prev-tab", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_CONTROL, VK_SHIFT}, VK_TAB)
		fmt.Fprint(w, "Chrome previous tab")
	})

	mux.HandleFunc("/chrome-incognito", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_CONTROL, VK_SHIFT}, 'N')
		fmt.Fprint(w, "Chrome incognito tab")
	})

	mux.HandleFunc("/chrome-back", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_MENU}, VK_LEFT)
		fmt.Fprint(w, "Chrome back")
	})

	mux.HandleFunc("/spotify-search", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_CONTROL}, 'L')
		fmt.Fprint(w, "Spotify search")
	})

	mux.HandleFunc("/code-terminal", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_CONTROL}, VK_OEM_3)
		fmt.Fprint(w, "Open terminal")
	})

	mux.HandleFunc("/open-path", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Query().Get("path")
		if path != "" {
			var err error
			isUWP := strings.HasPrefix(strings.ToLower(path), "shell:appsfolder\\") || strings.Contains(path, "!")
			if !isUWP {
				if _, statErr := os.Stat(path); os.IsNotExist(statErr) && !strings.Contains(path, ":\\") && !strings.Contains(path, ":/") && !strings.HasPrefix(path, "http") {
					isUWP = true
				}
			}

			if isUWP {
				appPath := path
				if !strings.HasPrefix(strings.ToLower(appPath), "shell:appsfolder\\") {
					appPath = "shell:AppsFolder\\" + appPath
				}
				err = exec.Command("cmd", "/C", "start", "", "explorer.exe", appPath).Run()
			} else {
				err = exec.Command("cmd", "/C", "start", "", path).Run()
			}

			if err != nil {
				http.Error(w, "Error: "+err.Error(), http.StatusInternalServerError)
				return
			}
			fmt.Fprint(w, "Opened")
		}
	})

	mux.HandleFunc("/open-app", func(w http.ResponseWriter, r *http.Request) {
		appId := r.URL.Query().Get("id")
		if appId == "" {
			appId = r.URL.Query().Get("path")
		}
		if appId != "" {
			appPath := appId
			if !strings.HasPrefix(strings.ToLower(appPath), "shell:appsfolder\\") {
				appPath = "shell:AppsFolder\\" + appPath
			}
			err := exec.Command("cmd", "/C", "start", "", "explorer.exe", appPath).Run()
			if err != nil {
				http.Error(w, "Error: "+err.Error(), http.StatusInternalServerError)
				return
			}
			fmt.Fprint(w, "Opened")
		}
	})

	mux.HandleFunc("/installed-apps", func(w http.ResponseWriter, r *http.Request) {
		out, err := exec.Command("powershell", "-NoProfile", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; Get-StartApps | ConvertTo-Json").Output()
		if err != nil {
			http.Error(w, "Failed to list installed apps", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(out)
	})

	mux.HandleFunc("/press-combo", func(w http.ResponseWriter, r *http.Request) {
		keysStr := r.URL.Query().Get("keys")
		if keysStr != "" {
			sendKeysString(keysStr)
			fmt.Fprint(w, "Combo sent")
		}
	})

	mux.HandleFunc("/code-save-all", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_CONTROL, VK_SHIFT}, 'S')
		fmt.Fprint(w, "Saved all")
	})

	mux.HandleFunc("/code-format", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_MENU, VK_SHIFT}, 'F')
		fmt.Fprint(w, "Formatted")
	})

	mux.HandleFunc("/code-find-file", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_CONTROL}, 'P')
		fmt.Fprint(w, "Find file")
	})

	mux.HandleFunc("/code-run", func(w http.ResponseWriter, r *http.Request) {
		sendKey(VK_F5)
		fmt.Fprint(w, "Run")
	})

	mux.HandleFunc("/weather", func(w http.ResponseWriter, r *http.Request) {
		openUrl("https://www.google.com/search?q=hava+durumu")
		fmt.Fprint(w, "Weather opened")
	})

	mux.HandleFunc("/press-key", func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Query().Get("key")
		if key != "" {
			sendKeysString(key)
			fmt.Fprintf(w, "Key pressed: %s", key)
		}
	})

	mux.HandleFunc("/open-browser", func(w http.ResponseWriter, r *http.Request) {
		openUrl("https://www.google.com")
		fmt.Fprint(w, "Browser opened")
	})

	mux.HandleFunc("/open-youtube", func(w http.ResponseWriter, r *http.Request) {
		openUrl("https://www.youtube.com")
		fmt.Fprint(w, "YouTube opened")
	})

	mux.HandleFunc("/open-spotify", func(w http.ResponseWriter, r *http.Request) {
		exec.Command("cmd", "/C", "start spotify:").Run()
		fmt.Fprint(w, "Spotify opened")
	})

	mux.HandleFunc("/close-window", func(w http.ResponseWriter, r *http.Request) {
		sendKeyCombo([]uint16{VK_MENU}, VK_F4)
		fmt.Fprint(w, "Window closed")
	})

	mux.HandleFunc("/open-chrome", func(w http.ResponseWriter, r *http.Request) {
		exec.Command("cmd", "/C", "start chrome").Run()
		fmt.Fprint(w, "Chrome opened")
	})

	mux.HandleFunc("/open-notepad", func(w http.ResponseWriter, r *http.Request) {
		exec.Command("cmd", "/C", "start notepad").Run()
		fmt.Fprint(w, "Notepad opened")
	})

	mux.HandleFunc("/lock-pc", func(w http.ResponseWriter, r *http.Request) {
		exec.Command("rundll32.exe", "user32.dll,LockWorkStation").Run()
		fmt.Fprint(w, "PC locked")
	})

	mux.HandleFunc("/show-desktop", func(w http.ResponseWriter, r *http.Request) {
		runPowerShell(`(New-Object -ComObject Shell.Application).ToggleDesktop()`)
		fmt.Fprint(w, "Desktop toggled")
	})

	mux.HandleFunc("/task-manager", func(w http.ResponseWriter, r *http.Request) {
		exec.Command("cmd", "/C", "start taskmgr").Run()
		fmt.Fprint(w, "Task Manager opened")
	})

	mux.HandleFunc("/toggle-mic", func(w http.ResponseWriter, r *http.Request) {
		// WM_APPCOMMAND = 0x0319
		// APPCOMMAND_MICROPHONE_VOLUME_MUTE = 24
		// HWND_BROADCAST = 0xFFFF
		procSendMessageW.Call(uintptr(0xFFFF), uintptr(0x0319), 0, uintptr(24<<16))
		fmt.Fprint(w, "Microphone toggled")
	})

	mux.HandleFunc("/active-app", func(w http.ResponseWriter, r *http.Request) {
		activeApp, activeTitle := getForegroundWindowInfo()
		data := map[string]string{
			"activeApp":   activeApp,
			"activeTitle": activeTitle,
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(data)
	})

	mux.HandleFunc("/stats", func(w http.ResponseWriter, r *http.Request) {
		activeApp, activeTitle := getForegroundWindowInfo()
		ramPct, ramTot, ramUse := getMemoryStats()
		hasBattery, batteryPct, batteryCharging := getBatteryStats()
		media := getMediaInfo()
		mediaPlaying := "false"
		if isAudioPlaying() {
			mediaPlaying = "true"
		}

		statsMutex.RLock()
		cpu := currentCpuLoad
		cpuName := cachedCpuName
		gpuName := cachedGpuName
		gpuTemp := cachedGpuTemp
		gpuUse := cachedGpuUse
		statsMutex.RUnlock()

		stats := map[string]string{
			"cpu":             cpu,
			"ram":             ramPct,
			"hasBattery":      hasBattery,
			"battery":         batteryPct,
			"batteryCharging": batteryCharging,
			"media":           media,
			"mediaPlaying":    mediaPlaying,
			"gpuTemp":         gpuTemp,
			"gpuUse":          gpuUse,
			"cpuName":         cpuName,
			"ramTot":          ramTot,
			"ramUse":          ramUse,
			"gpuName":         gpuName,
			"activeApp":       activeApp,
			"activeTitle":     activeTitle,
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(stats)
	})

	mux.HandleFunc("/windows-tab", func(w http.ResponseWriter, r *http.Request) {
		var inputDownWin INPUT
		inputDownWin.Type = INPUT_KEYBOARD
		kiDownWin := (*KEYBDINPUT)(unsafe.Pointer(&inputDownWin.Data[0]))
		kiDownWin.Vk = 0x5B // VK_LWIN
		kiDownWin.Flags = 0

		var inputDownTab INPUT
		inputDownTab.Type = INPUT_KEYBOARD
		kiDownTab := (*KEYBDINPUT)(unsafe.Pointer(&inputDownTab.Data[0]))
		kiDownTab.Vk = 0x09 // VK_TAB
		kiDownTab.Flags = 0

		var inputUpTab INPUT
		inputUpTab.Type = INPUT_KEYBOARD
		kiUpTab := (*KEYBDINPUT)(unsafe.Pointer(&inputUpTab.Data[0]))
		kiUpTab.Vk = 0x09
		kiUpTab.Flags = KEYEVENTF_KEYUP

		var inputUpWin INPUT
		inputUpWin.Type = INPUT_KEYBOARD
		kiUpWin := (*KEYBDINPUT)(unsafe.Pointer(&inputUpWin.Data[0]))
		kiUpWin.Vk = 0x5B
		kiUpWin.Flags = KEYEVENTF_KEYUP

		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputDownWin)), uintptr(unsafe.Sizeof(inputDownWin)))
		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputDownTab)), uintptr(unsafe.Sizeof(inputDownTab)))
		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputUpTab)), uintptr(unsafe.Sizeof(inputUpTab)))
		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputUpWin)), uintptr(unsafe.Sizeof(inputUpWin)))
		fmt.Fprint(w, "Windows Tab sent")
	})

	mux.HandleFunc("/send-key", func(w http.ResponseWriter, r *http.Request) {
		vkStr := r.URL.Query().Get("vk")
		vk, _ := strconv.ParseUint(vkStr, 0, 16)
		sendKey(uint16(vk))
		fmt.Fprint(w, "Key sent")
	})

	mux.HandleFunc("/backspace", func(w http.ResponseWriter, r *http.Request) {
		sendKey(VK_BACK)
		fmt.Fprint(w, "Backspace sent")
	})

	mux.HandleFunc("/enter", func(w http.ResponseWriter, r *http.Request) {
		sendKey(VK_RETURN)
		fmt.Fprint(w, "Enter sent")
	})

	mux.HandleFunc("/alt-tab", func(w http.ResponseWriter, r *http.Request) {
		log.Println("Alt+Tab command received")
		// Alt Down
		var inputAltDown INPUT
		inputAltDown.Type = INPUT_KEYBOARD
		kiAltDown := (*KEYBDINPUT)(unsafe.Pointer(&inputAltDown.Data[0]))
		kiAltDown.Vk = VK_MENU
		kiAltDown.Flags = 0
		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputAltDown)), uintptr(unsafe.Sizeof(inputAltDown)))
		time.Sleep(50 * time.Millisecond)

		// Tab Down
		var inputTabDown INPUT
		inputTabDown.Type = INPUT_KEYBOARD
		kiTabDown := (*KEYBDINPUT)(unsafe.Pointer(&inputTabDown.Data[0]))
		kiTabDown.Vk = VK_TAB
		kiTabDown.Flags = 0
		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputTabDown)), uintptr(unsafe.Sizeof(inputTabDown)))
		time.Sleep(50 * time.Millisecond)

		// Tab Up
		var inputTabUp INPUT
		inputTabUp.Type = INPUT_KEYBOARD
		kiTabUp := (*KEYBDINPUT)(unsafe.Pointer(&inputTabUp.Data[0]))
		kiTabUp.Vk = VK_TAB
		kiTabUp.Flags = KEYEVENTF_KEYUP
		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputTabUp)), uintptr(unsafe.Sizeof(inputTabUp)))
		time.Sleep(50 * time.Millisecond)

		// Alt Up
		var inputAltUp INPUT
		inputAltUp.Type = INPUT_KEYBOARD
		kiAltUp := (*KEYBDINPUT)(unsafe.Pointer(&inputAltUp.Data[0]))
		kiAltUp.Vk = VK_MENU
		kiAltUp.Flags = KEYEVENTF_KEYUP
		procSendInput.Call(1, uintptr(unsafe.Pointer(&inputAltUp)), uintptr(unsafe.Sizeof(inputAltUp)))

		fmt.Fprint(w, "Alt+Tab sent")
	})

	var wsUpgrader = websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			return isAllowedOrigin(r.Header.Get("Origin"))
		},
		ReadBufferSize:  2048,
		WriteBufferSize: 2048,
	}

	mux.HandleFunc("/ws/mouse", func(w http.ResponseWriter, r *http.Request) {
		conn, err := wsUpgrader.Upgrade(w, r, nil)
		if err != nil {
			log.Println("[WebSocket] Upgrade error:", err)
			return
		}
		defer conn.Close()

		if tcpConn, ok := conn.UnderlyingConn().(*net.TCPConn); ok {
			_ = tcpConn.SetNoDelay(true)
		}

		smoother := newMouseSmoother()
		defer smoother.stop()

		var wsWriteMu sync.Mutex
		var lastAck time.Time

		for {
			messageType, p, err := conn.ReadMessage()
			if err != nil {
				break
			}

			if messageType == websocket.TextMessage {
				msg := strings.TrimSpace(string(p))
				if msg == "" {
					continue
				}

				// Ultra-fast compact text protocol:
				// "m <dx> <dy>" -> move (sub-pixel float smoothed at 125Hz)
				// "c <left|right|middle>" -> click
				// "d <left|right>" -> button down (drag)
				// "u <left|right>" -> button up (drop)
				// "s <delta>" -> scroll
				if strings.HasPrefix(msg, "m ") {
					parts := strings.Split(msg, " ")
					if len(parts) >= 3 {
						dx, errX := strconv.ParseFloat(parts[1], 64)
						dy, errY := strconv.ParseFloat(parts[2], 64)
						if errX == nil && errY == nil && !math.IsNaN(dx) && !math.IsNaN(dy) {
							smoother.add(dx, dy)
							// Mobil Wi-Fi yongasının tek yönlü trafikte PS-Poll uyku moduna
							// girmesini önlemek için aktif hareket sırasında 45ms'de bir hafif yanıt gönder.
							if time.Since(lastAck) >= 45*time.Millisecond {
								lastAck = time.Now()
								wsWriteMu.Lock()
								_ = conn.WriteMessage(websocket.TextMessage, []byte("k"))
								wsWriteMu.Unlock()
							}
						}
					}
				} else if strings.HasPrefix(msg, "c ") {
					btn := strings.TrimPrefix(msg, "c ")
					switch btn {
					case "left":
						mouseEvent(MOUSEEVENTF_LEFTDOWN, 0, 0, 0)
						mouseEvent(MOUSEEVENTF_LEFTUP, 0, 0, 0)
					case "right":
						mouseEvent(MOUSEEVENTF_RIGHTDOWN, 0, 0, 0)
						mouseEvent(MOUSEEVENTF_RIGHTUP, 0, 0, 0)
					case "middle":
						mouseEvent(0x0020, 0, 0, 0) // MOUSEEVENTF_MIDDLEDOWN
						mouseEvent(0x0040, 0, 0, 0) // MOUSEEVENTF_MIDDLEUP
					}
				} else if strings.HasPrefix(msg, "d ") {
					btn := strings.TrimPrefix(msg, "d ")
					if btn == "left" {
						mouseEvent(MOUSEEVENTF_LEFTDOWN, 0, 0, 0)
					} else if btn == "right" {
						mouseEvent(MOUSEEVENTF_RIGHTDOWN, 0, 0, 0)
					}
				} else if strings.HasPrefix(msg, "u ") {
					btn := strings.TrimPrefix(msg, "u ")
					if btn == "left" {
						mouseEvent(MOUSEEVENTF_LEFTUP, 0, 0, 0)
					} else if btn == "right" {
						mouseEvent(MOUSEEVENTF_RIGHTUP, 0, 0, 0)
					}
				} else if strings.HasPrefix(msg, "s ") {
					deltaStr := strings.TrimPrefix(msg, "s ")
					delta, _ := strconv.ParseInt(deltaStr, 10, 32)
					mouseEvent(MOUSEEVENTF_WHEEL, 0, 0, uint32(int32(delta*120)))
				} else if msg == "ping" {
					wsWriteMu.Lock()
					_ = conn.WriteMessage(websocket.TextMessage, []byte("pong"))
					wsWriteMu.Unlock()
				} else if strings.HasPrefix(msg, "{") {
					// Fallback for JSON messages
					var data struct {
						Type   string  `json:"type"`
						Dx     float64 `json:"dx"`
						Dy     float64 `json:"dy"`
						Button string  `json:"button"`
						Delta  int     `json:"delta"`
					}
					if json.Unmarshal(p, &data) == nil {
						switch data.Type {
						case "move":
							smoother.add(data.Dx, data.Dy)
						case "click":
							if data.Button == "right" {
								mouseEvent(MOUSEEVENTF_RIGHTDOWN, 0, 0, 0)
								mouseEvent(MOUSEEVENTF_RIGHTUP, 0, 0, 0)
							} else {
								mouseEvent(MOUSEEVENTF_LEFTDOWN, 0, 0, 0)
								mouseEvent(MOUSEEVENTF_LEFTUP, 0, 0, 0)
							}
						case "scroll":
							mouseEvent(MOUSEEVENTF_WHEEL, 0, 0, uint32(int32(data.Delta*120)))
						}
					}
				}
			}
		}
	})

	mux.HandleFunc("/mouse-move", func(w http.ResponseWriter, r *http.Request) {
		dxStr := r.URL.Query().Get("dx")
		dyStr := r.URL.Query().Get("dy")
		dx, _ := strconv.ParseInt(dxStr, 10, 32)
		dy, _ := strconv.ParseInt(dyStr, 10, 32)

		mouseEvent(MOUSEEVENTF_MOVE, int32(dx), int32(dy), 0)

		fmt.Fprint(w, "Moved")
	})

	mux.HandleFunc("/mouse-click", func(w http.ResponseWriter, r *http.Request) {
		btn := r.URL.Query().Get("button")
		log.Printf("[Mouse] Click: %s\n", btn)

		switch btn {
		case "left":
			procMouseEvent.Call(uintptr(MOUSEEVENTF_LEFTDOWN), 0, 0, 0, 0)
			procMouseEvent.Call(uintptr(MOUSEEVENTF_LEFTUP), 0, 0, 0, 0)
		case "right":
			procMouseEvent.Call(uintptr(MOUSEEVENTF_RIGHTDOWN), 0, 0, 0, 0)
			procMouseEvent.Call(uintptr(MOUSEEVENTF_RIGHTUP), 0, 0, 0, 0)
		}
		fmt.Fprint(w, "Clicked")
	})

	mux.HandleFunc("/mouse-scroll", func(w http.ResponseWriter, r *http.Request) {
		delta, _ := strconv.ParseInt(r.URL.Query().Get("delta"), 10, 32)
		procMouseEvent.Call(uintptr(MOUSEEVENTF_WHEEL), 0, 0, uintptr(int32(delta*120)), 0)
		fmt.Fprint(w, "Scrolled")
	})

	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		// 32MB max file size
		r.ParseMultipartForm(32 << 20)

		file, handler, err := r.FormFile("file")
		if err != nil {
			log.Println("File upload error:", err)
			http.Error(w, "Failed to read uploaded file", http.StatusInternalServerError)
			return
		}
		defer file.Close()

		log.Printf("Receiving file: %s (%d bytes)\n", handler.Filename, handler.Size)

		// User Desktop path with collision-safe naming
		homeDir, _ := os.UserHomeDir()
		baseName := filepath.Base(handler.Filename)
		ext := filepath.Ext(baseName)
		stem := strings.TrimSuffix(baseName, ext)
		desktopDir := filepath.Join(homeDir, "Desktop")
		desktopPath := filepath.Join(desktopDir, baseName)
		for idx := 1; ; idx++ {
			if _, statErr := os.Stat(desktopPath); os.IsNotExist(statErr) {
				break
			}
			desktopPath = filepath.Join(desktopDir, fmt.Sprintf("%s (%d)%s", stem, idx, ext))
		}

		dst, err := os.Create(desktopPath)
		if err != nil {
			log.Println("File creation error:", err)
			http.Error(w, "Failed to save file", http.StatusInternalServerError)
			return
		}
		defer dst.Close()

		if _, err := io.Copy(dst, file); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		fmt.Fprintf(w, "Saved: %s", filepath.Base(desktopPath))
	})

	mux.HandleFunc("/speak", func(w http.ResponseWriter, r *http.Request) {
		text := r.URL.Query().Get("text")
		if text != "" {
			go speak(text)
		}
		fmt.Fprint(w, "Speech started")
	})

	mux.HandleFunc("/shutdown", func(w http.ResponseWriter, r *http.Request) {
		log.Println("Shutting down computer in 3 seconds!")
		fmt.Println("Shutting down computer in 3 seconds!")
		exec.Command("cmd", "/c", "shutdown /s /f /t 3").Start()
		fmt.Fprint(w, "Shutting down")
	})

	mux.HandleFunc("/restart", func(w http.ResponseWriter, r *http.Request) {
		log.Println("Restarting computer in 3 seconds!")
		exec.Command("cmd", "/c", "shutdown /r /f /t 3").Start()
		fmt.Fprint(w, "Restarting")
	})

	mux.HandleFunc("/sleep", func(w http.ResponseWriter, r *http.Request) {
		log.Println("Putting computer to sleep")
		fmt.Fprint(w, "Sleeping")
		go func() {
			time.Sleep(500 * time.Millisecond)
			procSetSuspendState.Call(0, 0, 0)
		}()
	})

	mux.HandleFunc("/hibernate", func(w http.ResponseWriter, r *http.Request) {
		log.Println("Hibernating computer")
		exec.Command("cmd", "/c", "shutdown /h").Start()
		fmt.Fprint(w, "Hibernating")
	})

	mux.HandleFunc("/logoff", func(w http.ResponseWriter, r *http.Request) {
		log.Println("Logging off user session")
		exec.Command("cmd", "/c", "shutdown /l").Start()
		fmt.Fprint(w, "Logging off")
	})

	mux.HandleFunc("/shutdown-timer", func(w http.ResponseWriter, r *http.Request) {
		minutes := r.URL.Query().Get("minutes")
		if minutes == "" {
			http.Error(w, "minutes parameter is required", http.StatusBadRequest)
			return
		}

		var m int
		fmt.Sscanf(minutes, "%d", &m)
		seconds := m * 60

		log.Printf("Computer scheduled to shut down in %d minute(s)\n", m)
		fmt.Printf("Computer scheduled to shut down in %d minute(s)\n", m)

		cmdStr := fmt.Sprintf("shutdown /s /f /t %d", seconds)
		exec.Command("cmd", "/c", cmdStr).Start()
		fmt.Fprintf(w, "Scheduled shutdown in %d minute(s)", m)
	})

	mux.HandleFunc("/shutdown-abort", func(w http.ResponseWriter, r *http.Request) {
		log.Println("Shutdown timer aborted")
		fmt.Println("Shutdown timer aborted")
		exec.Command("cmd", "/c", "shutdown /a").Start()
		fmt.Fprint(w, "Shutdown aborted")
	})

	mux.HandleFunc("/type-text", func(w http.ResponseWriter, r *http.Request) {
		text := r.URL.Query().Get("text")
		if text != "" {
			typeString(text)
		}
		fmt.Fprint(w, "Typed")
	})

	mux.HandleFunc("/what-is-playing", func(w http.ResponseWriter, r *http.Request) {
		info := getMediaInfo()
		var message string
		if info == "" {
			message = "Şu an ne çaldığını bulamadım."
		} else {
			message = "Şu an çalıyor: " + info
		}
		fmt.Fprint(w, message)
	})

	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "OK")
	})

	mux.HandleFunc("/drives", func(w http.ResponseWriter, r *http.Request) {
		var drives []string
		for _, drive := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
			d := string(drive) + ":\\"
			_, err := os.Stat(d)
			if err == nil {
				drives = append(drives, d)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(drives)
	})

	mux.HandleFunc("/list-dir", func(w http.ResponseWriter, r *http.Request) {
		dirPath := r.URL.Query().Get("path")
		if dirPath == "" {
			http.Error(w, "Path is required", http.StatusBadRequest)
			return
		}

		entries, err := os.ReadDir(dirPath)
		if err != nil {
			http.Error(w, "Cannot read directory: "+err.Error(), http.StatusInternalServerError)
			return
		}

		type FileInfo struct {
			Name    string `json:"name"`
			IsDir   bool   `json:"isDir"`
			Size    int64  `json:"size"`
			ModTime string `json:"modTime"`
		}

		var files []FileInfo
		count := 0
		for _, entry := range entries {
			if count >= 500 { // Limit list to 500 items to prevent performance issues
				break
			}
			info, err := entry.Info()
			var size int64
			var modTime string
			if err == nil {
				size = info.Size()
				modTime = info.ModTime().Format(time.RFC3339)
			}
			files = append(files, FileInfo{
				Name:    entry.Name(),
				IsDir:   entry.IsDir(),
				Size:    size,
				ModTime: modTime,
			})
			count++
		}

		if len(entries) > 500 {
			w.Header().Set("X-List-Truncated", "1")
			w.Header().Set("X-Total-Count", strconv.Itoa(len(entries)))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(files)
	})

	mux.HandleFunc("/rename-file", func(w http.ResponseWriter, r *http.Request) {
		targetPath := r.URL.Query().Get("path")
		newName := strings.TrimSpace(r.URL.Query().Get("newName"))
		if targetPath == "" || newName == "" {
			http.Error(w, "Path and newName are required", http.StatusBadRequest)
			return
		}
		if filepath.Base(newName) != newName || newName == "." || newName == ".." || strings.ContainsAny(newName, `/\:*?"<>|`) {
			http.Error(w, "Invalid file name", http.StatusBadRequest)
			return
		}
		newPath := filepath.Join(filepath.Dir(targetPath), newName)
		if err := os.Rename(targetPath, newPath); err != nil {
			http.Error(w, "Cannot rename: "+err.Error(), http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, "Renamed")
	})

	mux.HandleFunc("/delete-file", func(w http.ResponseWriter, r *http.Request) {
		targetPath := r.URL.Query().Get("path")
		if targetPath == "" {
			http.Error(w, "Path is required", http.StatusBadRequest)
			return
		}
		err := os.RemoveAll(targetPath)
		if err != nil {
			http.Error(w, "Cannot delete file: "+err.Error(), http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, "Deleted")
	})

	mux.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
		filePath := r.URL.Query().Get("path")
		if filePath == "" {
			http.Error(w, "Path is required", http.StatusBadRequest)
			return
		}
		info, err := os.Stat(filePath)
		if err != nil {
			http.Error(w, "File not found: "+err.Error(), http.StatusNotFound)
			return
		}
		if info.IsDir() {
			http.Error(w, "Cannot download a directory", http.StatusBadRequest)
			return
		}
		fileName := filepath.Base(filePath)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
		http.ServeFile(w, r, filePath)
	})

	authToken = loadOrCreateAuthToken()

	// Get Local IP
	localIP := "127.0.0.1"
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err == nil {
		defer conn.Close()
		localAddr := conn.LocalAddr().(*net.UDPAddr)
		localIP = localAddr.IP.String()
	}
	serverLocalIP = localIP

	asciiArt := `
██████╗ ███████╗███████╗██╗  ██╗██████╗  █████╗ ███╗   ██╗███████╗██╗     
██╔══██╗██╔════╝██╔════╝██║ ██╔╝██╔══██╗██╔══██╗████╗  ██║██╔════╝██║     
██║  ██║█████╗  ███████╗█████╔╝ ██████╔╝███████║██╔██╗ ██║█████╗  ██║     
██║  ██║██╔══╝  ╚════██║██╔═██╗ ██╔═══╝ ██╔══██║██║╚██╗██║██╔══╝  ██║     
██████╔╝███████╗███████║██║  ██╗██║     ██║  ██║██║ ╚████║███████╗███████╗
╚═════╝ ╚══════╝╚══════╝╚═╝  ╚═╝╚═╝     ╚═╝  ╚═╝╚═╝  ╚═══╝╚══════╝╚══════╝
`
	printBannerAndQR := func() {
		fmt.Println(asciiArt)
		fmt.Printf("DeskPanel Server Started\n")
		fmt.Printf("Listening Port: %s\n", port)
		fmt.Printf("IP Address: %s\n", localIP)
		fmt.Printf("Auth Token: %s\n", authToken)

		qrConfig := qrterminal.Config{
			Level:     qrterminal.L,
			Writer:    os.Stdout,
			BlackChar: qrterminal.BLACK,
			WhiteChar: qrterminal.WHITE,
			QuietZone: 1,
		}
		qrData := fmt.Sprintf("deskpanel://%s:%s?token=%s", localIP, port, authToken)
		qrterminal.GenerateWithConfig(qrData, qrConfig)

		fmt.Println("Open the DeskPanel app on your phone and scan the QR code.")
		fmt.Println("Tip: Minimize (_) this window to hide DeskPanel to the Windows System Tray.")
	}

	printBannerAndQR()
	startSystemTray(localIP, port, printBannerAndQR)

	err = http.ListenAndServe("0.0.0.0:"+port, enableCORS(authMiddleware(encryptionMiddleware(mux))))
	if err != nil {
		removeTrayIcon()
		if ownsConsoleWindow {
			showFatalErrorBox(fmt.Sprintf("Sunucu %s portunda başlatılamadı:\n%v", port, err))
		}
		log.Fatal("Failed to start server: ", err)
	}
}
