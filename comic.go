package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	_ "golang.org/x/image/webp"
)

type ComicBook struct {
	Meta      BookMeta
	Pages     []string // zip entry names or extracted temp file paths
	zipReader *zip.ReadCloser
	zipFiles  map[string]*zip.File
	tmpDir    string

	mu          sync.Mutex
	prefetchIdx int
	prefetchImg image.Image
	prefetching int
}

func isImageName(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
		return true
	}
	return false
}

func OpenComic(meta BookMeta) (*ComicBook, error) {
	ext := strings.ToLower(filepath.Ext(meta.Path))
	if ext == ".cbz" || ext == ".zip" {
		zr, err := zip.OpenReader(meta.Path)
		if err != nil {
			return nil, err
		}
		cb := &ComicBook{
			Meta:        meta,
			zipReader:   zr,
			zipFiles:    make(map[string]*zip.File),
			prefetchIdx: -1,
			prefetching: -1,
		}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || strings.HasPrefix(filepath.Base(f.Name), ".") || strings.Contains(f.Name, "__MACOSX") {
				continue
			}
			if isImageName(f.Name) {
				cb.Pages = append(cb.Pages, f.Name)
				cb.zipFiles[f.Name] = f
			}
		}
		sort.Strings(cb.Pages)
		if len(cb.Pages) == 0 {
			_ = zr.Close()
			return nil, fmt.Errorf("压缩包内没有图片")
		}
		return cb, nil
	}

	tmpDir, err := os.MkdirTemp("", "zerobook_comic_*")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("7z", "e", "-y", "-o"+tmpDir, meta.Path)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, fmt.Errorf("解压失败: %s", strings.TrimSpace(string(out)))
	}
	cb := &ComicBook{Meta: meta, tmpDir: tmpDir, prefetchIdx: -1, prefetching: -1}
	entries, _ := os.ReadDir(tmpDir)
	for _, e := range entries {
		if !e.IsDir() && isImageName(e.Name()) {
			cb.Pages = append(cb.Pages, filepath.Join(tmpDir, e.Name()))
		}
	}
	sort.Strings(cb.Pages)
	if len(cb.Pages) == 0 {
		_ = os.RemoveAll(tmpDir)
		return nil, fmt.Errorf("压缩包内没有图片")
	}
	return cb, nil
}

func (cb *ComicBook) Close() {
	if cb == nil {
		return
	}
	cb.mu.Lock()
	cb.prefetchImg = nil
	cb.prefetchIdx = -1
	if cb.zipReader != nil {
		_ = cb.zipReader.Close()
		cb.zipReader = nil
	}
	cb.mu.Unlock()
	if cb.tmpDir != "" {
		_ = os.RemoveAll(cb.tmpDir)
		cb.tmpDir = ""
	}
}

func (cb *ComicBook) decodeRaw(idx int) (image.Image, error) {
	if idx < 0 || idx >= len(cb.Pages) {
		return nil, fmt.Errorf("page out of range")
	}
	cb.mu.Lock()
	zr := cb.zipReader
	var zf *zip.File
	if zr != nil {
		zf = cb.zipFiles[cb.Pages[idx]]
	}
	cb.mu.Unlock()

	var data []byte
	if zr != nil && zf != nil {
		cb.mu.Lock()
		rc, err := zf.Open()
		if err == nil {
			data, err = io.ReadAll(rc)
			_ = rc.Close()
		}
		cb.mu.Unlock()
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		data, err = os.ReadFile(cb.Pages[idx])
		if err != nil {
			return nil, err
		}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

func (cb *ComicBook) DecodePage(idx int) (image.Image, error) {
	cb.mu.Lock()
	if cb.prefetchIdx == idx && cb.prefetchImg != nil {
		img := cb.prefetchImg
		cb.mu.Unlock()
		cb.Prefetch(idx + 1)
		return img, nil
	}
	cb.mu.Unlock()
	img, err := cb.decodeRaw(idx)
	if err == nil {
		cb.Prefetch(idx + 1)
	}
	return img, err
}

// Prefetch decodes the next comic page asynchronously for instant page turns.
func (cb *ComicBook) Prefetch(idx int) {
	if idx < 0 || idx >= len(cb.Pages) {
		return
	}
	cb.mu.Lock()
	if cb.prefetchIdx == idx || cb.prefetching == idx || (cb.zipReader == nil && cb.tmpDir == "") {
		cb.mu.Unlock()
		return
	}
	cb.prefetching = idx
	cb.mu.Unlock()

	go func() {
		img, err := cb.decodeRaw(idx)
		cb.mu.Lock()
		if cb.prefetching == idx {
			cb.prefetching = -1
		}
		if err == nil && img != nil {
			cb.prefetchIdx = idx
			cb.prefetchImg = img
		}
		cb.mu.Unlock()
	}()
}

// DrawImageFit renders src scaled into (dx, dy, dw, dh) preserving aspect ratio.
func (fb *Framebuffer) DrawImageFit(src image.Image, dx, dy, dw, dh int, fillWidth bool, bg color.RGBA) {
	if src == nil || dw <= 0 || dh <= 0 {
		return
	}
	fb.FillRect(dx, dy, dw, dh, bg)
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return
	}
	var tw, th int
	if fillWidth {
		tw = dw
		th = sh * dw / sw
	} else {
		if sw*dh >= sh*dw {
			tw = dw
			th = sh * dw / sw
		} else {
			th = dh
			tw = sw * dh / sh
		}
	}
	if tw < 1 {
		tw = 1
	}
	if th < 1 {
		th = 1
	}
	ox := dx + (dw-tw)/2
	oy := dy
	if !fillWidth {
		oy = dy + (dh-th)/2
	}
	for y := 0; y < dh; y++ {
		py := dy + y
		syf := py - oy
		if syf < 0 || syf >= th {
			continue
		}
		sy := b.Min.Y + syf*sh/th
		for x := 0; x < dw; x++ {
			px := dx + x
			sxf := px - ox
			if sxf < 0 || sxf >= tw {
				continue
			}
			sx := b.Min.X + sxf*sw/tw
			r, g, bl, _ := src.At(sx, sy).RGBA()
			fb.SetPixel(px, py, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(bl >> 8), 255})
		}
	}
}
