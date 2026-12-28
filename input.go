package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type Key int

const (
	KeyNone Key = iota
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyPageUp
	KeyPageDown
	KeyHome
	KeyEnd
	KeyEnter
	KeySpace
	KeyEsc
	KeyBackspace
	KeyDelete
	KeyTab
	KeyQ
	KeyD     // Directory / TOC
	KeyB     // Bookmarks list
	KeyM     // Quick toggle bookmark
	KeyS     // Font size 12/14/16
	KeyN     // Font style Sans/Serif
	KeyP     // Pixel 1-bit mode toggle
	KeyT     // Theme picker
	KeyU     // LAN upload
	KeyH     // Help
	KeyA     // Auto-scroll toggle
	KeyR     // Refresh bookshelf
	KeyG     // Jump %
	KeyL     // Backlight brightness
	KeyI     // View inline EPUB image
	KeySlash // Full-text search
	KeyLineLess
	KeyLineMore
)

// InputEvent carries both the semantic navigation key and raw ASCII character (for Search / % Jump).
type InputEvent struct {
	Key Key
	Ch  rune
}

// Linux evdev keycodes (from input-event-codes.h)
const (
	evKey     = 0x01
	eviocGrab = 0x40044590 // _IOW('E', 0x90, int)

	codeEsc       = 1
	code1         = 2
	code2         = 3
	code3         = 4
	code4         = 5
	code5         = 6
	code6         = 7
	code7         = 8
	code8         = 9
	code9         = 10
	code0         = 11
	codeMinus     = 12
	codeEqual     = 13
	codeBackspace = 14
	codeTab       = 15
	codeQ         = 16
	codeW         = 17
	codeE         = 18
	codeR         = 19
	codeT         = 20
	codeY         = 21
	codeU         = 22
	codeI         = 23
	codeO         = 24
	codeP         = 25
	codeLBrace    = 26 // [
	codeRBrace    = 27 // ]
	codeEnter     = 28
	codeA         = 30
	codeS         = 31
	codeD         = 32
	codeF         = 33 // CP0 built-in UP
	codeG         = 34
	codeH         = 35
	codeJ         = 36
	codeK         = 37
	codeL         = 38
	codeZ         = 44 // CP0 built-in LEFT
	codeX         = 45 // CP0 built-in DOWN
	codeC         = 46 // CP0 built-in RIGHT
	codeV         = 47
	codeB         = 48
	codeN         = 49
	codeM         = 50
	codeDot       = 52
	codeSlash     = 53
	codeSpace     = 57
	codeKPMinus   = 74
	codeKPPlus    = 78
	codeKPEnter   = 96
	codeHome      = 102
	codeUp        = 103
	codePageUp    = 104
	codeLeft      = 105
	codeRight     = 106
	codeEnd       = 107
	codeDown      = 108
	codePageDown  = 109
	codeDelete    = 111
)

type Input struct {
	file    *os.File
	grabbed bool
	events  chan InputEvent
	done    chan struct{}
}

func findKeyboardDevice() string {
	if _, err := os.Stat("/dev/input/cardputer-zero-internal"); err == nil {
		return "/dev/input/cardputer-zero-internal"
	}
	entries, err := filepath.Glob("/sys/class/input/event*/device/name")
	if err == nil {
		for _, p := range entries {
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			name := strings.ToLower(strings.TrimSpace(string(b)))
			if strings.Contains(name, "tca8418") || strings.Contains(name, "cardputer") {
				parts := strings.Split(p, string(os.PathSeparator))
				for _, part := range parts {
					if strings.HasPrefix(part, "event") {
						return "/dev/input/" + part
					}
				}
			}
		}
	}
	return "/dev/input/event3"
}

func OpenInput() (*Input, error) {
	dev := findKeyboardDevice()
	f, err := os.OpenFile(dev, os.O_RDONLY, 0)
	if err != nil {
		return nil, fmt.Errorf("open input %s: %w", dev, err)
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocGrab, 1)
	grabbed := errno == 0

	inp := &Input{
		file:    f,
		grabbed: grabbed,
		events:  make(chan InputEvent, 32),
		done:    make(chan struct{}),
	}
	go inp.readLoop()
	return inp, nil
}

func (in *Input) Close() {
	if in == nil {
		return
	}
	select {
	case <-in.done:
	default:
		close(in.done)
	}
	if in.file != nil {
		if in.grabbed {
			_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, in.file.Fd(), eviocGrab, 0)
			in.grabbed = false
		}
		_ = in.file.Close()
	}
}

func (in *Input) Events() <-chan InputEvent {
	return in.events
}

func (in *Input) readLoop() {
	var buf [24]byte
	for {
		n, err := in.file.Read(buf[:])
		if err != nil {
			return
		}
		if n < 24 {
			continue
		}
		evType := binary.LittleEndian.Uint16(buf[16:18])
		code := binary.LittleEndian.Uint16(buf[18:20])
		val := int32(binary.LittleEndian.Uint32(buf[20:24]))
		if evType != evKey || (val != 1 && val != 2) {
			continue
		}
		ev := InputEvent{
			Key: mapEvCode(code),
			Ch:  mapEvChar(code),
		}
		if ev.Key != KeyNone || ev.Ch != 0 {
			select {
			case in.events <- ev:
			default:
			}
		}
	}
}

// CardputerZero official navigation convention:
// F -> UP, X -> DOWN, Z -> LEFT, C -> RIGHT
// Plus native Fn-layer KEY_UP / KEY_DOWN / KEY_LEFT / KEY_RIGHT / PAGEUP / PAGEDOWN / HOME / END.
func mapEvCode(code uint16) Key {
	switch code {
	case codeUp, codeF:
		return KeyUp
	case codeDown, codeX:
		return KeyDown
	case codeLeft, codeZ:
		return KeyLeft
	case codeRight, codeC:
		return KeyRight
	case codePageUp:
		return KeyPageUp
	case codePageDown:
		return KeyPageDown
	case codeHome:
		return KeyHome
	case codeEnd:
		return KeyEnd
	case codeEnter, codeKPEnter:
		return KeyEnter
	case codeSpace:
		return KeySpace
	case codeEsc:
		return KeyEsc
	case codeBackspace:
		return KeyBackspace
	case codeDelete:
		return KeyDelete
	case codeTab:
		return KeyTab
	case codeQ:
		return KeyQ
	case codeD:
		return KeyD
	case codeB:
		return KeyB
	case codeS:
		return KeyS
	case codeN:
		return KeyN
	case codeP:
		return KeyP
	case codeT:
		return KeyT
	case codeU:
		return KeyU
	case codeH:
		return KeyH
	case codeA:
		return KeyA
	case codeR:
		return KeyR
	case codeM:
		return KeyM
	case codeG:
		return KeyG
	case codeL:
		return KeyL
	case codeI:
		return KeyI
	case codeSlash:
		return KeySlash
	case codeLBrace, codeMinus, codeKPMinus:
		return KeyLineLess
	case codeRBrace, codeEqual, codeKPPlus:
		return KeyLineMore
	default:
		return KeyNone
	}
}

func mapEvChar(code uint16) rune {
	switch code {
	case code0:
		return '0'
	case code1:
		return '1'
	case code2:
		return '2'
	case code3:
		return '3'
	case code4:
		return '4'
	case code5:
		return '5'
	case code6:
		return '6'
	case code7:
		return '7'
	case code8:
		return '8'
	case code9:
		return '9'
	case codeA:
		return 'a'
	case codeB:
		return 'b'
	case codeC:
		return 'c'
	case codeD:
		return 'd'
	case codeE:
		return 'e'
	case codeF:
		return 'f'
	case codeG:
		return 'g'
	case codeH:
		return 'h'
	case codeI:
		return 'i'
	case codeJ:
		return 'j'
	case codeK:
		return 'k'
	case codeL:
		return 'l'
	case codeM:
		return 'm'
	case codeN:
		return 'n'
	case codeO:
		return 'o'
	case codeP:
		return 'p'
	case codeQ:
		return 'q'
	case codeR:
		return 'r'
	case codeS:
		return 's'
	case codeT:
		return 't'
	case codeU:
		return 'u'
	case codeV:
		return 'v'
	case codeW:
		return 'w'
	case codeX:
		return 'x'
	case codeY:
		return 'y'
	case codeZ:
		return 'z'
	case codeSpace:
		return ' '
	case codeDot:
		return '.'
	case codeMinus, codeKPMinus:
		return '-'
	default:
		return 0
	}
}
