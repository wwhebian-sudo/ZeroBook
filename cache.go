package main

import (
	"crypto/sha1"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
)

type CachedPagination struct {
	Title    string
	Chapters []Chapter
	Pages    []Page
	ParaCnt  int
}

func cacheDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "zerobook", "cache")
}

func paginationCachePath(meta BookMeta, style, size, lineGap, areaW, areaH int) string {
	fi, err := os.Stat(meta.Path)
	var mtime int64
	if err == nil {
		mtime = fi.ModTime().Unix()
	}
	sig := fmt.Sprintf("v2|%s|%d|%d|%d|%d|%d|%d|%d", meta.Path, meta.Size, mtime, style, size, lineGap, areaW, areaH)
	sum := sha1.Sum([]byte(sig))
	return filepath.Join(cacheDir(), fmt.Sprintf("%x.gob", sum[:10]))
}

func loadPaginationCache(meta BookMeta, style, size, lineGap, areaW, areaH int) (*CachedPagination, bool) {
	p := paginationCachePath(meta, style, size, lineGap, areaW, areaH)
	f, err := os.Open(p)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	var cp CachedPagination
	if err := gob.NewDecoder(f).Decode(&cp); err != nil || len(cp.Pages) == 0 {
		return nil, false
	}
	return &cp, true
}

func savePaginationCache(meta BookMeta, style, size, lineGap, areaW, areaH int, b *Book, pages []Page) {
	if b == nil || len(pages) == 0 {
		return
	}
	dir := cacheDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return
	}
	p := paginationCachePath(meta, style, size, lineGap, areaW, areaH)
	tmp := p + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return
	}
	cp := CachedPagination{
		Title:    b.Meta.Title,
		Chapters: b.Chapters,
		Pages:    pages,
		ParaCnt:  len(b.Paragraphs),
	}
	err = gob.NewEncoder(f).Encode(&cp)
	_ = f.Close()
	if err == nil {
		_ = os.Rename(tmp, p)
	} else {
		_ = os.Remove(tmp)
	}
}
