//go:build windows

package tui

import (
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"unsafe"
)

const (
	winEnableProcessedInput         = 0x0001
	winEnableLineInput              = 0x0002
	winEnableEchoInput              = 0x0004
	winEnableWindowInput            = 0x0008
	winEnableVirtualTerminalInput   = 0x0200
	winEnableProcessedOutput        = 0x0001
	winEnableVirtualTerminalProcess = 0x0004
	winDisableNewlineAutoReturn     = 0x0008
	winCPUTF8                       = 65001
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode             = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
	procGetConsoleOutputCP         = kernel32.NewProc("GetConsoleOutputCP")
	procSetConsoleOutputCP         = kernel32.NewProc("SetConsoleOutputCP")
	procGetConsoleCP               = kernel32.NewProc("GetConsoleCP")
	procSetConsoleCP               = kernel32.NewProc("SetConsoleCP")
)

type winCoord struct {
	X int16
	Y int16
}

type winSmallRect struct {
	Left   int16
	Top    int16
	Right  int16
	Bottom int16
}

type winConsoleScreenBufferInfo struct {
	Size              winCoord
	CursorPosition    winCoord
	Attributes        uint16
	Window            winSmallRect
	MaximumWindowSize winCoord
}

type termiosState struct {
	inHandle  uintptr
	outHandle uintptr
	inMode    uint32
	outMode   uint32
	inCP      uint32
	outCP     uint32
}

func init() {
	// Automatically enable UTF-8 and ANSI Virtual Terminal Processing on real Windows consoles
	// (Windows Terminal, powershell.exe, cmd.exe) so --help, --snapshot, and boot animation render cleanly.
	outHandle := os.Stdout.Fd()
	var outMode uint32
	if r1, _, _ := procGetConsoleMode.Call(outHandle, uintptr(unsafe.Pointer(&outMode))); r1 != 0 {
		newOut := outMode | winEnableProcessedOutput | winEnableVirtualTerminalProcess
		_, _, _ = procSetConsoleMode.Call(outHandle, uintptr(newOut))
		_, _, _ = procSetConsoleOutputCP.Call(uintptr(winCPUTF8))
		_, _, _ = procSetConsoleCP.Call(uintptr(winCPUTF8))
	}
}

func isInteractiveConsole() bool {
	var inMode, outMode uint32
	rIn, _, _ := procGetConsoleMode.Call(os.Stdin.Fd(), uintptr(unsafe.Pointer(&inMode)))
	rOut, _, _ := procGetConsoleMode.Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&outMode)))
	return rIn != 0 && rOut != 0
}

func notifySignals(sigCh chan<- os.Signal) {
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
}

func enableRawMode(fd int) (*termiosState, error) {
	inHandle := uintptr(fd)
	outHandle := os.Stdout.Fd()

	var origIn, origOut uint32
	if r1, _, _ := procGetConsoleMode.Call(inHandle, uintptr(unsafe.Pointer(&origIn))); r1 == 0 {
		return nil, fmt.Errorf("stdin is not a real Windows console (Windows PowerShell ISE does not support ANSI TUI; run in Windows Terminal 'wt.exe' or 'powershell.exe')")
	}
	if r1, _, _ := procGetConsoleMode.Call(outHandle, uintptr(unsafe.Pointer(&origOut))); r1 == 0 {
		return nil, fmt.Errorf("stdout is not a real Windows console (Windows PowerShell ISE does not support ANSI TUI; run in Windows Terminal 'wt.exe' or 'powershell.exe')")
	}

	origInCP, _, _ := procGetConsoleCP.Call()
	origOutCP, _, _ := procGetConsoleOutputCP.Call()

	_, _, _ = procSetConsoleCP.Call(uintptr(winCPUTF8))
	_, _, _ = procSetConsoleOutputCP.Call(uintptr(winCPUTF8))

	rawOut := origOut | winEnableProcessedOutput | winEnableVirtualTerminalProcess | winDisableNewlineAutoReturn
	_, _, _ = procSetConsoleMode.Call(outHandle, uintptr(rawOut))

	rawIn := (origIn &^ (winEnableLineInput | winEnableEchoInput | winEnableProcessedInput)) | winEnableVirtualTerminalInput
	if r1, _, err := procSetConsoleMode.Call(inHandle, uintptr(rawIn)); r1 == 0 {
		return nil, fmt.Errorf("failed to enable Windows console raw mode: %v", err)
	}

	return &termiosState{
		inHandle:  inHandle,
		outHandle: outHandle,
		inMode:    origIn,
		outMode:   origOut,
		inCP:      uint32(origInCP),
		outCP:     uint32(origOutCP),
	}, nil
}

func disableRawMode(fd int, state *termiosState) {
	if state == nil {
		return
	}
	_, _, _ = procSetConsoleMode.Call(state.inHandle, uintptr(state.inMode))
	_, _, _ = procSetConsoleMode.Call(state.outHandle, uintptr(state.outMode))
	if state.inCP != 0 {
		_, _, _ = procSetConsoleCP.Call(uintptr(state.inCP))
	}
	if state.outCP != 0 {
		_, _, _ = procSetConsoleOutputCP.Call(uintptr(state.outCP))
	}
}

func (a *App) updateTermSize() {
	if cols, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && cols >= 76 {
		if lines, err2 := strconv.Atoi(os.Getenv("LINES")); err2 == nil && lines >= 18 {
			a.Width = cols - 1
			a.Height = lines
			return
		}
	}
	var csbi winConsoleScreenBufferInfo
	if r1, _, _ := procGetConsoleScreenBufferInfo.Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&csbi))); r1 != 0 {
		cols := int(csbi.Window.Right - csbi.Window.Left + 1)
		rows := int(csbi.Window.Bottom - csbi.Window.Top + 1)
		if cols > 0 && rows > 0 {
			w := cols - 1
			if w < 76 {
				w = 76
			}
			a.Width = w
			if rows >= 18 {
				a.Height = rows
			}
			return
		}
	}
	if cols, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && cols >= 76 {
		a.Width = cols - 1
	}
	if lines, err := strconv.Atoi(os.Getenv("LINES")); err == nil && lines >= 18 {
		a.Height = lines
	}
}
