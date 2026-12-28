package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type Bookmark struct {
	ParaIdx int    `json:"para_idx"`
	Snippet string `json:"snippet"`
	Created int64  `json:"created"`
}

type BookState struct {
	ParaIdx    int        `json:"para_idx"`
	LineOffset int        `json:"line_offset"`
	Progress   float64    `json:"progress"`
	LastOpened int64      `json:"last_opened"`
	Bookmarks  []Bookmark `json:"bookmarks,omitempty"`
}

type Config struct {
	ThemeIdx    int                  `json:"theme_idx"`
	FontSize    int                  `json:"font_size"`    // 12, 14, 16
	FontStyle   int                  `json:"font_style"`   // 0=Noto Sans SC, 1=Noto Serif SC
	PixelMode   bool                 `json:"pixel_mode"`   // false=smooth AA, true=crisp 1-bit
	LineGap     int                  `json:"line_gap"`     // extra px between lines (default 5)
	AutoScroll  int                  `json:"auto_scroll"`  // seconds per page (0=off)
	Books       map[string]BookState `json:"books"`
	LastBookKey string               `json:"last_book_key,omitempty"`
}

func defaultConfig() *Config {
	return &Config{
		ThemeIdx:  0,  // 夜间暗黑 (User's pick: F)
		FontSize:  14, // 14px Noto Sans CJK SC (User's pick: F)
		FontStyle: 0,  // Sans SC
		PixelMode: false,
		LineGap:   5,
		Books:     make(map[string]BookState),
	}
}

func configPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "zerobook", "state.json")
}

func booksDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Books")
}

func loadConfig() *Config {
	cfg := defaultConfig()
	data, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, cfg)
	if cfg.Books == nil {
		cfg.Books = make(map[string]BookState)
	}
	if cfg.ThemeIdx < 0 || cfg.ThemeIdx >= len(Themes) {
		cfg.ThemeIdx = 0
	}
	if cfg.FontSize != 12 && cfg.FontSize != 14 && cfg.FontSize != 16 {
		cfg.FontSize = 14
	}
	if cfg.FontStyle < 0 || cfg.FontStyle > 1 {
		cfg.FontStyle = 0
	}
	if cfg.LineGap < 2 || cfg.LineGap > 12 {
		cfg.LineGap = 5
	}
	return cfg
}

func (c *Config) Save() error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (c *Config) TouchBook(key string, paraIdx, lineOff int, progress float64) {
	st := c.Books[key]
	st.ParaIdx = paraIdx
	st.LineOffset = lineOff
	st.Progress = progress
	st.LastOpened = time.Now().Unix()
	c.Books[key] = st
	c.LastBookKey = key
}

func (c *Config) ToggleBookmark(key string, paraIdx int, snippet string) (added bool) {
	st := c.Books[key]
	for i, bm := range st.Bookmarks {
		if bm.ParaIdx == paraIdx {
			st.Bookmarks = append(st.Bookmarks[:i], st.Bookmarks[i+1:]...)
			c.Books[key] = st
			return false
		}
	}
	st.Bookmarks = append(st.Bookmarks, Bookmark{
		ParaIdx: paraIdx,
		Snippet: snippet,
		Created: time.Now().Unix(),
	})
	c.Books[key] = st
	return true
}
