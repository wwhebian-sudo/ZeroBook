package main

import (
	"encoding/binary"
	"fmt"
	"image/color"
	"os"
	"strconv"
	"strings"
)

const (
	ScreenW = 320
	ScreenH = 170
)

type Framebuffer struct {
	file   *os.File
	buf    [ScreenW * ScreenH]uint16
	raw    [ScreenW * ScreenH * 2]byte
	closed bool
}

func OpenFramebuffer() (*Framebuffer, error) {
	candidates := []string{"/dev/fb0", "/dev/fb_lcd"}
	var f *os.File
	var err error
	for _, p := range candidates {
		f, err = os.OpenFile(p, os.O_RDWR, 0)
		if err == nil {
			break
		}
	}
	if f == nil {
		return nil, fmt.Errorf("open framebuffer failed: %w", err)
	}
	return &Framebuffer{file: f}, nil
}

func (fb *Framebuffer) Close() {
	if fb != nil && fb.file != nil && !fb.closed {
		fb.closed = true
		_ = fb.file.Close()
	}
}

func (fb *Framebuffer) Clear(c color.RGBA) {
	px := toRGB565(c)
	for i := range fb.buf {
		fb.buf[i] = px
	}
}

func (fb *Framebuffer) SetPixel(x, y int, c color.RGBA) {
	if x < 0 || x >= ScreenW || y < 0 || y >= ScreenH {
		return
	}
	fb.buf[y*ScreenW+x] = toRGB565(c)
}

func (fb *Framebuffer) BlendPixel(x, y int, c color.RGBA, alpha uint8) {
	if x < 0 || x >= ScreenW || y < 0 || y >= ScreenH || alpha == 0 {
		return
	}
	idx := y*ScreenW + x
	fb.buf[idx] = blendRGB565(fb.buf[idx], c, alpha)
}

func (fb *Framebuffer) FillRect(x, y, w, h int, c color.RGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	x0 := x
	if x0 < 0 {
		x0 = 0
	}
	y0 := y
	if y0 < 0 {
		y0 = 0
	}
	x1 := x + w
	if x1 > ScreenW {
		x1 = ScreenW
	}
	y1 := y + h
	if y1 > ScreenH {
		y1 = ScreenH
	}
	px := toRGB565(c)
	for yy := y0; yy < y1; yy++ {
		off := yy * ScreenW
		for xx := x0; xx < x1; xx++ {
			fb.buf[off+xx] = px
		}
	}
}

func (fb *Framebuffer) FillRoundRect(x, y, w, h, r int, c color.RGBA) {
	if r <= 0 {
		fb.FillRect(x, y, w, h, c)
		return
	}
	if r*2 > w {
		r = w / 2
	}
	if r*2 > h {
		r = h / 2
	}
	fb.FillRect(x+r, y, w-2*r, h, c)
	fb.FillRect(x, y+r, r, h-2*r, c)
	fb.FillRect(x+w-r, y+r, r, h-2*r, c)
	rr := r * r
	for dy := 0; dy < r; dy++ {
		for dx := 0; dx < r; dx++ {
			cx := r - 1 - dx
			cy := r - 1 - dy
			if cx*cx+cy*cy <= rr {
				fb.SetPixel(x+dx, y+dy, c)
				fb.SetPixel(x+w-1-dx, y+dy, c)
				fb.SetPixel(x+dx, y+h-1-dy, c)
				fb.SetPixel(x+w-1-dx, y+h-1-dy, c)
			}
		}
	}
}

func (fb *Framebuffer) StrokeRect(x, y, w, h int, c color.RGBA) {
	fb.FillRect(x, y, w, 1, c)
	fb.FillRect(x, y+h-1, w, 1, c)
	fb.FillRect(x, y, 1, h, c)
	fb.FillRect(x+w-1, y, 1, h, c)
}

func (fb *Framebuffer) DrawHLine(x, y, w int, c color.RGBA) {
	fb.FillRect(x, y, w, 1, c)
}

func (fb *Framebuffer) Flush() {
	if fb.file == nil || fb.closed {
		return
	}
	for i, px := range fb.buf {
		binary.LittleEndian.PutUint16(fb.raw[i*2:], px)
	}
	_, _ = fb.file.WriteAt(fb.raw[:], 0)
}

// readBatteryPct returns 0..100 or -1 if unavailable.
func readBatteryPct() int {
	paths := []string{
		"/sys/class/power_supply/bq27220-0/capacity",
		"/sys/class/power_supply/BAT0/capacity",
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		v, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err == nil && v >= 0 && v <= 100 {
			return v
		}
	}
	return -1
}

// DrawBattery draws a tiny 14x8 pixel battery icon.
func (fb *Framebuffer) DrawBattery(x, y, pct int, fg, fill, bg color.RGBA) {
	fb.StrokeRect(x, y, 13, 8, fg)
	fb.FillRect(x+13, y+2, 2, 4, fg)
	if pct < 0 {
		return
	}
	innerW := 9 * pct / 100
	if innerW < 1 && pct > 0 {
		innerW = 1
	}
	fb.FillRect(x+2, y+2, 9, 4, bg)
	fb.FillRect(x+2, y+2, innerW, 4, fill)
}

const backlightDir = "/sys/class/backlight/backlight"

// readBacklight returns (current, max, ok).
func readBacklight() (int, int, bool) {
	cb, err := os.ReadFile(backlightDir + "/brightness")
	if err != nil {
		return 0, 100, false
	}
	mb, err := os.ReadFile(backlightDir + "/max_brightness")
	if err != nil {
		return 0, 100, false
	}
	cur, err1 := strconv.Atoi(strings.TrimSpace(string(cb)))
	mx, err2 := strconv.Atoi(strings.TrimSpace(string(mb)))
	if err1 != nil || err2 != nil || mx <= 0 {
		return 0, 100, false
	}
	return cur, mx, true
}

func writeBacklight(val int) error {
	_, mx, ok := readBacklight()
	if !ok {
		return fmt.Errorf("backlight unavailable")
	}
	if val < 0 {
		val = 0
	}
	if val > mx {
		val = mx
	}
	return os.WriteFile(backlightDir+"/brightness", []byte(strconv.Itoa(val)+"\n"), 0644)
}
