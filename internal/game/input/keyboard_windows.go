//go:build windows

package input

import (
	"log/slog"
	"sync"
	"syscall"
	"unsafe"

	"github.com/nobonobo/inputkit"
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
	"github.com/nobonobo/inputkit/rawinput"
)

// attachEngineKeyboard creates the engine's keyboard
// tracker without a source: on Windows the tracker is fed
// by the raw-input port once serviceRawInput installs it
// on the game window.
func attachEngineKeyboard(e *inputkit.Engine) *keyboard.Tracker {
	t := keyboard.NewTracker()
	e.AttachKeyboardTracker(t)
	return t
}

// attachEngineMouse creates the engine's mouse tracker
// without a source, the same way as the keyboard: the
// raw-input port feeds it once installed. No value is
// bound to the mouse; the tracker exists so the provider
// can tell whether the mouse is in use (see
// otherSourcesSignificant).
func attachEngineMouse(e *inputkit.Engine) *mouse.Tracker {
	t := mouse.NewTracker()
	e.AttachMouseTracker(t)
	return t
}

// rawInputState is the Windows raw-input installation:
// whether it has been attempted for good, and the port
// once installed.
type rawInputState struct {
	installed bool
	port      *rawinput.Port
}

var (
	rawUser32   = syscall.NewLazyDLL("user32.dll")
	rawComctl32 = syscall.NewLazyDLL("comctl32.dll")

	procEnumWindows        = rawUser32.NewProc("EnumWindows")
	procGetWindowThreadPID = rawUser32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible    = rawUser32.NewProc("IsWindowVisible")
	procGetWindow          = rawUser32.NewProc("GetWindow")
	procSetWindowSubclass  = rawComctl32.NewProc("SetWindowSubclass")
	procDefSubclassProc    = rawComctl32.NewProc("DefSubclassProc")
)

// gwOwner is GetWindow's GW_OWNER command: the window's
// owner, 0 for a top-level window of the game.
const gwOwner = 4

// wmActivateApp is the window message sent when a window
// belonging to another process becomes active or inactive:
// wParam is nonzero while the application is being
// activated, zero while it is being deactivated.
const wmActivateApp = 0x001c

// serviceRawInput installs the raw-input port on the game
// window: it registers Raw Input against the window and
// subclasses the window procedure so the window's
// messages are forwarded to the port. It is retried from
// Update until the window can be found; a failed
// registration is not retried (the warning is logged
// once) — the gamepad and the wheel keep working without
// it, only the keyboard needs the port.
func (p *Provider) serviceRawInput() {
	if p.raw.installed {
		return
	}
	hwnd := findGameWindow()
	if hwnd == 0 {
		return
	}
	p.raw.installed = true
	var kbs []*keyboard.Tracker
	if p.kb != nil {
		kbs = append(kbs, p.kb)
	}
	if p.ui != nil && p.ui.kb != nil {
		kbs = append(kbs, p.ui.kb)
	}
	var mss []*mouse.Tracker
	if p.ms != nil {
		mss = append(mss, p.ms)
	}
	port, err := rawinput.Register(hwnd, rawinput.Config{
		Keyboards: kbs,
		Mice:      mss,
		OnDeviceChange: func(bool, string) {
			p.deviceChanged.Store(true)
		},
	})
	if err != nil {
		slog.Warn("input: raw input unavailable", "error", err)
		return
	}
	if !installSubclass(hwnd, port, func(active bool) {
		p.defocused.Store(!active)
		if !active {
			// Stop the slip rumble on the spot, not at
			// the next game step: if the loop idles
			// while defocused, the motors must not be
			// left running. This runs on the window's
			// thread — the game's main thread — so it
			// cannot race the game loop.
			p.StopSlipRumble()
			p.StopWheelForce()
		}
	}) {
		slog.Warn("input: could not subclass the game window; keyboard unavailable")
		_ = port.Close()
		return
	}
	p.raw.port = port
	slog.Info("input: raw input port installed on the game window")
}

// findGameWindow locates this process's game window: the
// first visible top-level window it owns. The game owns
// exactly one (lacking creates it), so the first match is
// the game window.
var (
	enumResult      uintptr
	enumWindowsProc = sync.OnceValue(func() uintptr {
		return syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
			var pid uint32
			procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			if pid != uint32(syscall.Getpid()) {
				return 1 // keep enumerating
			}
			if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
				return 1
			}
			if owner, _, _ := procGetWindow.Call(hwnd, gwOwner); owner != 0 {
				return 1
			}
			enumResult = hwnd
			return 0 // stop
		})
	})
)

func findGameWindow() uintptr {
	enumResult = 0
	procEnumWindows.Call(enumWindowsProc(), 0)
	return enumResult
}

// The subclass: the port the window's messages are
// forwarded to, plus the activation handler the window's
// WM_ACTIVATEAPP messages feed. The procedure runs on the
// window's thread (lacking's main thread); it only
// forwards and chains — the port's decoding is fast and
// does no I/O, and the handlers just set flags the game
// loop consumes. There is one game window and one
// provider, so the slots are package-level.
var (
	subclassPort = struct {
		sync.Mutex
		port       *rawinput.Port
		onActivate func(bool)
	}{}
	subclassProc = sync.OnceValue(func() uintptr {
		return syscall.NewCallback(func(hwnd, msg, wParam, lParam, _, _ uintptr) uintptr {
			subclassPort.Lock()
			port := subclassPort.port
			onActivate := subclassPort.onActivate
			subclassPort.Unlock()
			if msg == wmActivateApp && onActivate != nil {
				onActivate(wParam != 0)
			}
			if port != nil {
				port.HandleMessage(uint32(msg), wParam, lParam)
			}
			ret, _, _ := procDefSubclassProc.Call(hwnd, msg, wParam, lParam)
			return ret
		})
	})
)

func installSubclass(hwnd uintptr, port *rawinput.Port, onActivate func(bool)) bool {
	subclassPort.Lock()
	subclassPort.port = port
	subclassPort.onActivate = onActivate
	subclassPort.Unlock()
	ret, _, _ := procSetWindowSubclass.Call(hwnd, subclassProc(), 1, 0)
	return ret != 0
}
