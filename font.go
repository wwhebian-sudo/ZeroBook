package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type glyphKey struct {
	style     int
	size      int
	pixelMode bool
	r         rune
}

type cachedGlyph struct {
	w, h     int
	ox, oy   int // offset from baseline pen position
	advance  int
	alpha    []byte
	lastUsed uint64
}

type faceEntry struct {
	face    font.Face
	ascent  int
	descent int
}

type FontEngine struct {
	mu       sync.Mutex
	sansFont *sfnt.Font
	serifFnt *sfnt.Font
	faces    map[string]faceEntry
	advCache map[string]map[rune]int
	cache    map[glyphKey]*cachedGlyph
	tick     uint64
	maxCache int
}

var fontPathsSans = []string{
	"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/truetype/noto/NotoSansSC-Regular.ttf",
}

var fontPathsSerif = []string{
	"/usr/share/fonts/opentype/noto/NotoSerifCJK-Regular.ttc",
	"/usr/share/fonts/noto-cjk/NotoSerifCJK-Regular.ttc",
	"/usr/share/fonts/truetype/noto/NotoSerifSC-Regular.ttf",
}

// mmapFile maps a font file read-only so startup doesn't copy 19-26MB into Go heap.
func mmapFile(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := int(fi.Size())
	if size == 0 {
		return nil, fmt.Errorf("empty font file: %s", p)
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, size, syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return os.ReadFile(p)
	}
	return data, nil
}

func loadSCFont(paths []string) (*sfnt.Font, error) {
	var lastErr error
	for _, p := range paths {
		data, err := mmapFile(p)
		if err != nil {
			lastErr = err
			continue
		}
		if strings.HasSuffix(strings.ToLower(p), ".ttc") {
			col, err := sfnt.ParseCollection(data)
			if err != nil {
				lastErr = err
				continue
			}
			var buf sfnt.Buffer
			var fallback *sfnt.Font
			for i := 0; i < col.NumFonts(); i++ {
				f, err := col.Font(i)
				if err != nil {
					continue
				}
				if fallback == nil {
					fallback = f
				}
				fam, _ := f.Name(&buf, sfnt.NameIDFamily)
				full, _ := f.Name(&buf, sfnt.NameIDFull)
				if strings.Contains(fam, "SC") || strings.Contains(full, "SC") {
					if !strings.Contains(fam, "Mono") && !strings.Contains(full, "Mono") {
						return f, nil
					}
				}
			}
			if fallback != nil {
				return fallback, nil
			}
		} else {
			f, err := sfnt.Parse(data)
			if err != nil {
				lastErr = err
				continue
			}
			return f, nil
		}
	}
	return nil, fmt.Errorf("no CJK font found: %w", lastErr)
}

func NewFontEngine() (*FontEngine, error) {
	sans, err := loadSCFont(fontPathsSans)
	if err != nil {
		return nil, err
	}
	return &FontEngine{
		sansFont: sans,
		faces:    make(map[string]faceEntry),
		advCache: make(map[string]map[rune]int),
		cache:    make(map[glyphKey]*cachedGlyph, 512),
		maxCache: 1536,
	}, nil
}

func (fe *FontEngine) getFace(style, size int) (faceEntry, error) {
	if style == 1 && fe.serifFnt == nil {
		serif, err := loadSCFont(fontPathsSerif)
		if err != nil {
			style = 0
		} else {
			fe.serifFnt = serif
		}
	}
	k := fmt.Sprintf("%d:%d", style, size)
	if e, ok := fe.faces[k]; ok {
		return e, nil
	}
	sf := fe.sansFont
	if style == 1 && fe.serifFnt != nil {
		sf = fe.serifFnt
	}
	fc, err := opentype.NewFace(sf, &opentype.FaceOptions{
		Size:    float64(size),
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return faceEntry{}, err
	}
	m := fc.Metrics()
	e := faceEntry{
		face:    fc,
		ascent:  m.Ascent.Ceil(),
		descent: m.Descent.Ceil(),
	}
	fe.faces[k] = e
	return e, nil
}

// FastMeasurer caches rune advance widths without rasterizing any glyph bitmap.
// Used by Paginate() so 1.8MB+ novels paginate in <150ms instead of 10+ seconds!
type FastMeasurer struct {
	face    font.Face
	size    int
	advMap  map[rune]int
	fallback int
}

func (fe *FontEngine) NewMeasurer(style, size int) *FastMeasurer {
	fe.mu.Lock()
	defer fe.mu.Unlock()
	if style == 1 && fe.serifFnt == nil {
		if serif, err := loadSCFont(fontPathsSerif); err == nil {
			fe.serifFnt = serif
		} else {
			style = 0
		}
	}
	k := fmt.Sprintf("%d:%d", style, size)
	advMap, ok := fe.advCache[k]
	if !ok {
		advMap = make(map[rune]int, 512)
		fe.advCache[k] = advMap
	}
	e, err := fe.getFace(style, size)
	if err != nil {
		return &FastMeasurer{size: size, advMap: advMap, fallback: size / 2}
	}
	fb := size / 2
	if a, ok := e.face.GlyphAdvance('?'); ok {
		fb = (a + 32).Floor()
	}
	return &FastMeasurer{
		face:     e.face,
		size:     size,
		advMap:   advMap,
		fallback: fb,
	}
}

func (fm *FastMeasurer) Advance(r rune) int {
	if r == '\t' {
		return fm.size * 2
	}
	if a, ok := fm.advMap[r]; ok {
		return a
	}
	// Fast path for standard CJK Unified Ideographs (fixed full-width advance in Noto CJK)
	if r >= 0x4E00 && r <= 0x9FFF {
		if a, ok := fm.advMap[0x4E00]; ok {
			fm.advMap[r] = a
			return a
		}
	}
	if fm.face == nil {
		return fm.fallback
	}
	adv, ok := fm.face.GlyphAdvance(r)
	if !ok {
		fm.advMap[r] = fm.fallback
		return fm.fallback
	}
	px := (adv + 32).Floor()
	if px < 0 {
		px = 0
	}
	fm.advMap[r] = px
	return px
}

func (fm *FastMeasurer) Measure(s string) int {
	w := 0
	for _, r := range s {
		w += fm.Advance(r)
	}
	return w
}

func (fe *FontEngine) getGlyph(style, size int, pixelMode bool, r rune) *cachedGlyph {
	k := glyphKey{style: style, size: size, pixelMode: pixelMode, r: r}
	fe.tick++
	if g, ok := fe.cache[k]; ok {
		g.lastUsed = fe.tick
		return g
	}
	if len(fe.cache) >= fe.maxCache {
		fe.evictHalf()
	}
	e, err := fe.getFace(style, size)
	if err != nil {
		return &cachedGlyph{advance: size / 2}
	}
	adv, ok := e.face.GlyphAdvance(r)
	if !ok {
		adv, _ = e.face.GlyphAdvance('?')
	}
	advPx := (adv + 32).Floor()
	if advPx < 0 {
		advPx = 0
	}
	bounds, mask, maskp, _, ok := e.face.Glyph(fixed.Point26_6{}, r)
	if !ok || bounds.Empty() {
		g := &cachedGlyph{advance: advPx, lastUsed: fe.tick}
		fe.cache[k] = g
		return g
	}
	w := bounds.Dx()
	h := bounds.Dy()
	alpha := make([]byte, w*h)
	dst := image.NewAlpha(image.Rect(0, 0, w, h))
	draw.DrawMask(dst, dst.Bounds(), image.Opaque, image.Point{}, mask, maskp, draw.Src)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := dst.AlphaAt(x, y).A
			if pixelMode {
				if a >= 115 {
					a = 255
				} else {
					a = 0
				}
			}
			alpha[y*w+x] = a
		}
	}
	g := &cachedGlyph{
		w:        w,
		h:        h,
		ox:       bounds.Min.X,
		oy:       bounds.Min.Y,
		advance:  advPx,
		alpha:    alpha,
		lastUsed: fe.tick,
	}
	fe.cache[k] = g
	return g
}

func (fe *FontEngine) evictHalf() {
	if fe.tick < 2 {
		fe.cache = make(map[glyphKey]*cachedGlyph, 512)
		return
	}
	cutoff := fe.tick - uint64(fe.maxCache/2)
	for k, g := range fe.cache {
		if g.lastUsed < cutoff {
			delete(fe.cache, k)
		}
	}
	if len(fe.cache) >= fe.maxCache {
		fe.cache = make(map[glyphKey]*cachedGlyph, 512)
	}
}

func (fe *FontEngine) MeasureText(text string, style, size int) int {
	fm := fe.NewMeasurer(style, size)
	return fm.Measure(text)
}

func (fe *FontEngine) DrawText(fb *Framebuffer, x, y int, text string, style, size int, pixelMode bool, fg color.RGBA) int {
	fe.mu.Lock()
	defer fe.mu.Unlock()
	e, err := fe.getFace(style, size)
	if err != nil {
		return x
	}
	baseline := y + e.ascent
	penX := x
	for _, r := range text {
		if r == '\t' {
			penX += size * 2
			continue
		}
		g := fe.getGlyph(style, size, pixelMode, r)
		if g.w > 0 && g.h > 0 {
			gx0 := penX + g.ox
			gy0 := baseline + g.oy
			for gy := 0; gy < g.h; gy++ {
				py := gy0 + gy
				if py < 0 || py >= ScreenH {
					continue
				}
				row := gy * g.w
				for gx := 0; gx < g.w; gx++ {
					a := g.alpha[row+gx]
					if a == 0 {
						continue
					}
					fb.BlendPixel(gx0+gx, py, fg, a)
				}
			}
		}
		penX += g.advance
	}
	return penX
}

// DrawTextClipped draws text truncated with "…" if it exceeds maxW.
func (fe *FontEngine) DrawTextClipped(fb *Framebuffer, x, y, maxW int, text string, style, size int, pixelMode bool, fg color.RGBA) int {
	if maxW <= 0 || text == "" {
		return x
	}
	fm := fe.NewMeasurer(style, size)
	if fm.Measure(text) <= maxW {
		return fe.DrawText(fb, x, y, text, style, size, pixelMode, fg)
	}
	ellW := fm.Measure("…")
	runes := []rune(text)
	w := 0
	end := 0
	for i, r := range runes {
		rw := fm.Advance(r)
		if w+rw+ellW > maxW {
			break
		}
		w += rw
		end = i + 1
	}
	return fe.DrawText(fb, x, y, string(runes[:end])+"…", style, size, pixelMode, fg)
}
