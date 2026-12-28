package main

import (
	"fmt"
	"image"
	"os"
	"sort"
	"strconv"
	"time"
)

type View int

const (
	viewShelf View = iota
	viewReader
	viewComic
	viewTOC
	viewBookmarks
	viewThemes
	viewJump
	viewSearch
	viewBrightness
	viewImage
	viewUpload
	viewHelp
)

type App struct {
	fb      *Framebuffer
	fe      *FontEngine
	cfg     *Config
	inp     *Input
	upload  *UploadServer
	books   []BookMeta
	view    View
	prev    View
	shelfI  int
	shelfSc int

	book   *Book
	pages  []Page
	pageI  int
	comic      *ComicBook
	comicI     int
	comicImg   image.Image
	comicFillW bool
	tocI     int
	tocSc    int
	bmI      int
	bmSc     int
	themeI   int
	themeOld int

	// Jump %
	jumpPct int
	jumpBuf string

	// Search
	searchQuery string
	searchHits  []SearchHit
	searchI     int
	searchSc    int

	// Brightness
	blCur int
	blMax int

	// EPUB covers & inline image
	covers    map[string]image.Image
	coverNone map[string]bool
	inlineImg image.Image
	imgFillW  bool

	toast     string
	toastEnd  time.Time
	dirty     bool
	quit      bool
	uploadChg chan struct{}
	lastAuto  time.Time
	batPct    int
	batTime   time.Time
}

const (
	readerPadX = 6
	readerPadY = 4
	barH       = 15
	readerW    = ScreenW - readerPadX*2
	readerH    = ScreenH - barH - readerPadY - 2
)

func NewApp(fb *Framebuffer, fe *FontEngine, inp *Input, cfg *Config) *App {
	a := &App{
		fb:        fb,
		fe:        fe,
		inp:       inp,
		cfg:       cfg,
		dirty:     true,
		uploadChg: make(chan struct{}, 4),
		batPct:    readBatteryPct(),
		batTime:   time.Now(),
		covers:    make(map[string]image.Image),
		coverNone: make(map[string]bool),
		blCur:     50,
		blMax:     100,
	}
	a.upload = NewUploadServer(booksDir(), func() {
		select {
		case a.uploadChg <- struct{}{}:
		default:
		}
	})
	a.refreshBooks()
	return a
}

func (a *App) theme() Theme {
	return Themes[a.cfg.ThemeIdx]
}

func (a *App) setToast(msg string) {
	a.toast = msg
	a.toastEnd = time.Now().Add(1500 * time.Millisecond)
	a.dirty = true
}

func (a *App) refreshBooks() {
	list, _ := ScanBooks(booksDir())
	// Sort by LastOpened desc, then title
	sort.SliceStable(list, func(i, j int) bool {
		li := a.cfg.Books[list[i].Key].LastOpened
		lj := a.cfg.Books[list[j].Key].LastOpened
		if li != lj {
			return li > lj
		}
		return list[i].Title < list[j].Title
	})
	a.books = list
	if a.shelfI >= len(a.books) && len(a.books) > 0 {
		a.shelfI = len(a.books) - 1
	}
	if a.shelfI < 0 {
		a.shelfI = 0
	}
	a.dirty = true
}

func (a *App) showLoading(msg string) {
	t := a.theme()
	w, h := 168, 34
	x, y := (ScreenW-w)/2, (ScreenH-h)/2
	a.fb.FillRoundRect(x, y, w, h, 6, t.SelectBG)
	a.fb.StrokeRect(x, y, w, h, t.Accent)
	tw := a.fe.MeasureText(msg, 0, 12)
	a.fe.DrawText(a.fb, x+(w-tw)/2, y+9, msg, 0, 12, false, t.SelectFG)
	a.fb.Flush()
}

func (a *App) openBook(meta BookMeta) {
	a.showLoading("正在打开 " + meta.Format + " ...")
	if isComicFormat(meta.Format) {
		if a.comic != nil {
			a.comic.Close()
			a.comic = nil
		}
		cb, err := OpenComic(meta)
		if err != nil {
			a.setToast("打开失败: " + err.Error())
			return
		}
		a.comic = cb
		a.comicI = a.cfg.Books[meta.Key].ParaIdx
		if a.comicI < 0 || a.comicI >= len(cb.Pages) {
			a.comicI = 0
		}
		a.loadComicPage()
		a.view = viewComic
		a.saveComicProgress()
		a.dirty = true
		return
	}
	// Fast path: load pagination cache from disk if available!
	targetPara := a.cfg.Books[meta.Key].ParaIdx
	if cp, ok := loadPaginationCache(meta, a.cfg.FontStyle, a.cfg.FontSize, a.cfg.LineGap, readerW, readerH); ok {
		a.book = &Book{
			Meta:     meta,
			Chapters: cp.Chapters,
		}
		if cp.Title != "" {
			a.book.Meta.Title = cp.Title
		}
		a.pages = cp.Pages
		a.pageI = FindPageByPara(a.pages, targetPara)
		a.view = viewReader
		a.lastAuto = time.Now()
		a.saveProgress()
		a.dirty = true
		return
	}
	b, err := LoadBook(meta)
	if err != nil {
		a.setToast("打开失败: " + err.Error())
		return
	}
	a.book = b
	a.repaginate(targetPara)
	a.view = viewReader
	a.lastAuto = time.Now()
	a.saveProgress()
	a.dirty = true
}

func (a *App) ensureBookLoaded() bool {
	if a.book == nil {
		return false
	}
	if len(a.book.Paragraphs) > 0 {
		return true
	}
	a.showLoading("正在加载正文...")
	b, err := LoadBook(a.book.Meta)
	if err != nil {
		a.setToast("加载失败: " + err.Error())
		return false
	}
	a.book = b
	return true
}

func (a *App) loadComicPage() {
	if a.comic == nil {
		return
	}
	img, err := a.comic.DecodePage(a.comicI)
	if err != nil {
		a.comicImg = nil
		a.setToast("图片解码失败")
		return
	}
	a.comicImg = img
}

func (a *App) saveComicProgress() {
	if a.comic == nil || len(a.comic.Pages) == 0 {
		return
	}
	pct := float64(a.comicI+1) * 100.0 / float64(len(a.comic.Pages))
	a.cfg.TouchBook(a.comic.Meta.Key, a.comicI, 0, pct)
	_ = a.cfg.Save()
}

func (a *App) repaginate(targetPara int) {
	if a.book == nil {
		return
	}
	if !a.ensureBookLoaded() {
		return
	}
	a.pages = Paginate(a.book, a.fe, a.cfg.FontStyle, a.cfg.FontSize, a.cfg.LineGap, readerW, readerH)
	savePaginationCache(a.book.Meta, a.cfg.FontStyle, a.cfg.FontSize, a.cfg.LineGap, readerW, readerH, a.book, a.pages)
	a.pageI = FindPageByPara(a.pages, targetPara)
	if a.pageI >= len(a.pages) {
		a.pageI = len(a.pages) - 1
	}
	if a.pageI < 0 {
		a.pageI = 0
	}
}

func (a *App) saveProgress() {
	if a.book == nil || len(a.pages) == 0 {
		return
	}
	p := a.pages[a.pageI]
	pct := float64(a.pageI+1) * 100.0 / float64(len(a.pages))
	a.cfg.TouchBook(a.book.Meta.Key, p.StartPara, 0, pct)
	_ = a.cfg.Save()
}

func (a *App) Run() {
	defer func() {
		a.upload.Stop()
		if a.comic != nil {
			a.saveComicProgress()
			a.comic.Close()
		}
		if a.book != nil {
			a.saveProgress()
		} else {
			_ = a.cfg.Save()
		}
	}()

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	a.render()
	for !a.quit {
		select {
		case ev := <-a.inp.Events():
			a.handleEvent(ev)
		case <-a.uploadChg:
			a.refreshBooks()
			a.dirty = true
		case now := <-ticker.C:
			if now.Sub(a.batTime) > 30*time.Second {
				a.batPct = readBatteryPct()
				a.batTime = now
				a.dirty = true
			}
			if a.toast != "" && now.After(a.toastEnd) {
				a.toast = ""
				a.dirty = true
			}
			if a.view == viewReader && a.cfg.AutoScroll > 0 && a.book != nil {
				if now.Sub(a.lastAuto) >= time.Duration(a.cfg.AutoScroll)*time.Second {
					a.lastAuto = now
					if a.pageI < len(a.pages)-1 {
						a.pageI++
						a.saveProgress()
						a.dirty = true
					} else {
						a.cfg.AutoScroll = 0
						a.setToast("已到末页，自动翻页关闭")
					}
				}
			}
			// Keep clock minute fresh
			if now.Second() == 0 {
				a.dirty = true
			}
		}
		if a.dirty {
			a.render()
			a.dirty = false
		}
	}
}

func (a *App) openThemePicker() {
	a.prev = a.view
	a.themeOld = a.cfg.ThemeIdx
	a.themeI = a.cfg.ThemeIdx
	a.view = viewThemes
	a.dirty = true
}

func (a *App) cycleFontSize() {
	sizes := []int{12, 14, 16}
	next := 14
	for i, s := range sizes {
		if s == a.cfg.FontSize {
			next = sizes[(i+1)%len(sizes)]
			break
		}
	}
	a.cfg.FontSize = next
	if a.book != nil && len(a.pages) > 0 {
		a.showLoading(fmt.Sprintf("排版中 %dpx ...", next))
		a.repaginate(a.pages[a.pageI].StartPara)
	}
	_ = a.cfg.Save()
	a.setToast(fmt.Sprintf("字号: %dpx", next))
}

func (a *App) toggleFontStyle() {
	a.cfg.FontStyle = 1 - a.cfg.FontStyle
	if a.book != nil && len(a.pages) > 0 {
		a.showLoading("切换字体排版中...")
		a.repaginate(a.pages[a.pageI].StartPara)
	}
	_ = a.cfg.Save()
	if a.cfg.FontStyle == 1 {
		a.setToast("字体: 宋体 (Serif)")
	} else {
		a.setToast("字体: 黑体 (Sans)")
	}
}

func (a *App) togglePixelMode() {
	a.cfg.PixelMode = !a.cfg.PixelMode
	_ = a.cfg.Save()
	if a.cfg.PixelMode {
		a.setToast("渲染: 1-bit 点阵风")
	} else {
		a.setToast("渲染: 平滑抗锯齿")
	}
}

func (a *App) cycleAutoScroll() {
	opts := []int{0, 5, 8, 12, 20}
	next := 0
	for i, v := range opts {
		if v == a.cfg.AutoScroll {
			next = opts[(i+1)%len(opts)]
			break
		}
	}
	a.cfg.AutoScroll = next
	a.lastAuto = time.Now()
	if next == 0 {
		a.setToast("自动翻页: 关闭")
	} else {
		a.setToast(fmt.Sprintf("自动翻页: %ds/页", next))
	}
}

func (a *App) handleEvent(ev InputEvent) {
	k := ev.Key
	a.dirty = true
	switch a.view {
	case viewShelf:
		a.handleShelfKey(k)
	case viewReader:
		a.handleReaderKey(k)
	case viewComic:
		a.handleComicKey(k)
	case viewTOC:
		a.handleTOCKey(k)
	case viewBookmarks:
		a.handleBookmarkKey(k)
	case viewThemes:
		a.handleThemeKey(k)
	case viewJump:
		a.handleJumpEvent(ev)
	case viewSearch:
		a.handleSearchEvent(ev)
	case viewBrightness:
		a.handleBrightnessKey(k)
	case viewImage:
		a.handleImageKey(k)
	case viewUpload:
		if k == KeyEsc || k == KeyQ || k == KeyU || k == KeyEnter {
			a.upload.Stop()
			a.refreshBooks()
			a.view = viewShelf
		}
	case viewHelp:
		if k == KeyEsc || k == KeyQ || k == KeyH || k == KeyEnter || k == KeySpace {
			a.view = a.prev
		}
	}
}

func (a *App) handleShelfKey(k Key) {
	switch k {
	case KeyUp, KeyLeft, KeyPageUp:
		if a.shelfI > 0 {
			a.shelfI--
		}
	case KeyDown, KeyRight, KeyPageDown:
		if a.shelfI < len(a.books)-1 {
			a.shelfI++
		}
	case KeyHome:
		a.shelfI = 0
	case KeyEnd:
		if len(a.books) > 0 {
			a.shelfI = len(a.books) - 1
		}
	case KeyEnter, KeySpace:
		if len(a.books) > 0 {
			a.openBook(a.books[a.shelfI])
		}
	case KeyU:
		if err := a.upload.Start(); err != nil {
			a.setToast("启动传书失败: " + err.Error())
		} else {
			a.view = viewUpload
		}
	case KeyR:
		a.refreshBooks()
		a.setToast(fmt.Sprintf("已刷新 (%d 本)", len(a.books)))
	case KeyT:
		a.openThemePicker()
	case KeyL:
		a.openBrightness()
	case KeyS:
		a.cycleFontSize()
	case KeyN:
		a.toggleFontStyle()
	case KeyP:
		a.togglePixelMode()
	case KeyH:
		a.prev = viewShelf
		a.view = viewHelp
	case KeyQ, KeyEsc:
		a.quit = true
	}
}

func (a *App) handleReaderKey(k Key) {
	a.lastAuto = time.Now()
	switch k {
	case KeyRight, KeyDown, KeyPageDown, KeySpace, KeyEnter:
		if a.pageI < len(a.pages)-1 {
			a.pageI++
			a.saveProgress()
		} else {
			a.setToast("已经是最后一页")
		}
	case KeyLeft, KeyUp, KeyPageUp, KeyBackspace:
		if a.pageI > 0 {
			a.pageI--
			a.saveProgress()
		} else {
			a.setToast("已经是第一页")
		}
	case KeyHome:
		a.pageI = 0
		a.saveProgress()
		a.setToast("已回到首页")
	case KeyEnd:
		if len(a.pages) > 0 {
			a.pageI = len(a.pages) - 1
			a.saveProgress()
			a.setToast("已跳到末页")
		}
	case KeyD:
		a.tocI = 0
		if a.book != nil && len(a.pages) > 0 {
			curPara := a.pages[a.pageI].StartPara
			for i, ch := range a.book.Chapters {
				if ch.ParaIdx <= curPara {
					a.tocI = i
				} else {
					break
				}
			}
		}
		a.view = viewTOC
	case KeyB:
		a.bmI = 0
		a.view = viewBookmarks
	case KeyM:
		if a.book != nil && len(a.pages) > 0 {
			p := a.pages[a.pageI]
			snip := ""
			for _, l := range p.Lines {
				if l.Text != "" {
					snip = l.Text
					break
				}
			}
			added := a.cfg.ToggleBookmark(a.book.Meta.Key, p.StartPara, snip)
			_ = a.cfg.Save()
			if added {
				a.setToast("已添加书签")
			} else {
				a.setToast("已移除书签")
			}
		}
	case KeyS:
		a.cycleFontSize()
	case KeyN:
		a.toggleFontStyle()
	case KeyP:
		a.togglePixelMode()
	case KeyT:
		a.openThemePicker()
	case KeyG:
		if len(a.pages) > 0 {
			a.jumpPct = (a.pageI + 1) * 100 / len(a.pages)
			a.jumpBuf = ""
			a.view = viewJump
		}
	case KeySlash:
		a.searchI = 0
		a.searchSc = 0
		a.view = viewSearch
	case KeyL:
		a.openBrightness()
	case KeyI:
		if a.book != nil && a.book.Meta.Format == "EPUB" && len(a.pages) > 0 && a.pages[a.pageI].ImgPath != "" {
			a.showLoading("正在读取插图...")
			img, err := DecodeEPUBImage(a.book.Meta.Path, a.pages[a.pageI].ImgPath)
			if err != nil {
				a.setToast("插图读取失败")
			} else {
				a.inlineImg = img
				a.imgFillW = false
				a.view = viewImage
			}
		} else {
			a.setToast("本页无插图")
		}
	case KeyA:
		a.cycleAutoScroll()
	case KeyLineMore:
		if a.cfg.LineGap < 10 {
			a.cfg.LineGap++
			a.repaginate(a.pages[a.pageI].StartPara)
			_ = a.cfg.Save()
			a.setToast(fmt.Sprintf("行距: +%dpx", a.cfg.LineGap))
		}
	case KeyLineLess:
		if a.cfg.LineGap > 2 {
			a.cfg.LineGap--
			a.repaginate(a.pages[a.pageI].StartPara)
			_ = a.cfg.Save()
			a.setToast(fmt.Sprintf("行距: +%dpx", a.cfg.LineGap))
		}
	case KeyH:
		a.prev = viewReader
		a.view = viewHelp
	case KeyEsc, KeyQ:
		a.saveProgress()
		a.refreshBooks()
		a.view = viewShelf
	}
}

func (a *App) handleTOCKey(k Key) {
	if a.book == nil {
		a.view = viewReader
		return
	}
	switch k {
	case KeyUp:
		if a.tocI > 0 {
			a.tocI--
		}
	case KeyDown:
		if a.tocI < len(a.book.Chapters)-1 {
			a.tocI++
		}
	case KeyLeft, KeyPageUp:
		a.tocI -= 6
		if a.tocI < 0 {
			a.tocI = 0
		}
	case KeyRight, KeyPageDown:
		a.tocI += 6
		if a.tocI >= len(a.book.Chapters) {
			a.tocI = len(a.book.Chapters) - 1
		}
	case KeyHome:
		a.tocI = 0
	case KeyEnd:
		if len(a.book.Chapters) > 0 {
			a.tocI = len(a.book.Chapters) - 1
		}
	case KeyEnter, KeySpace:
		ch := a.book.Chapters[a.tocI]
		a.pageI = FindPageByPara(a.pages, ch.ParaIdx)
		a.saveProgress()
		a.view = viewReader
	case KeyEsc, KeyQ, KeyD:
		a.view = viewReader
	}
}

func (a *App) handleBookmarkKey(k Key) {
	if a.book == nil {
		a.view = viewReader
		return
	}
	st := a.cfg.Books[a.book.Meta.Key]
	bms := st.Bookmarks
	switch k {
	case KeyUp:
		if a.bmI > 0 {
			a.bmI--
		}
	case KeyDown:
		if a.bmI < len(bms)-1 {
			a.bmI++
		}
	case KeyM, KeyA:
		p := a.pages[a.pageI]
		snip := ""
		for _, l := range p.Lines {
			if l.Text != "" {
				snip = l.Text
				break
			}
		}
		added := a.cfg.ToggleBookmark(a.book.Meta.Key, p.StartPara, snip)
		_ = a.cfg.Save()
		if added {
			a.setToast("已添加书签")
		} else {
			a.setToast("已移除书签")
		}
	case KeyDelete, KeyBackspace, KeyR:
		if len(bms) > 0 && a.bmI < len(bms) {
			st.Bookmarks = append(bms[:a.bmI], bms[a.bmI+1:]...)
			a.cfg.Books[a.book.Meta.Key] = st
			_ = a.cfg.Save()
			if a.bmI >= len(st.Bookmarks) && a.bmI > 0 {
				a.bmI--
			}
			a.setToast("已删除书签")
		}
	case KeyEnter, KeySpace:
		if len(bms) > 0 && a.bmI < len(bms) {
			a.pageI = FindPageByPara(a.pages, bms[a.bmI].ParaIdx)
			a.saveProgress()
			a.view = viewReader
		}
	case KeyEsc, KeyQ, KeyB:
		a.view = viewReader
	}
}

func (a *App) openBrightness() {
	cur, mx, ok := readBacklight()
	if !ok {
		a.setToast("背光节点不可用")
		return
	}
	a.blCur = cur
	a.blMax = mx
	a.prev = a.view
	a.view = viewBrightness
}

func (a *App) handleBrightnessKey(k Key) {
	step := a.blMax / 20
	if step < 1 {
		step = 1
	}
	switch k {
	case KeyLeft, KeyDown, KeyLineLess:
		a.blCur -= step
		if a.blCur < 1 {
			a.blCur = 1
		}
		_ = writeBacklight(a.blCur)
	case KeyRight, KeyUp, KeyLineMore:
		a.blCur += step
		if a.blCur > a.blMax {
			a.blCur = a.blMax
		}
		_ = writeBacklight(a.blCur)
	case KeyEsc, KeyQ, KeyEnter, KeySpace, KeyL:
		a.view = a.prev
	}
}

func (a *App) handleJumpEvent(ev InputEvent) {
	if ev.Ch >= '0' && ev.Ch <= '9' && len(a.jumpBuf) < 3 {
		a.jumpBuf += string(ev.Ch)
		if v, err := strconv.Atoi(a.jumpBuf); err == nil {
			if v > 100 {
				v = 100
			}
			a.jumpPct = v
		}
		return
	}
	switch ev.Key {
	case KeyBackspace:
		if len(a.jumpBuf) > 0 {
			a.jumpBuf = a.jumpBuf[:len(a.jumpBuf)-1]
			if v, err := strconv.Atoi(a.jumpBuf); err == nil {
				a.jumpPct = v
			}
		}
	case KeyLeft:
		a.jumpBuf = ""
		a.jumpPct -= 10
		if a.jumpPct < 0 {
			a.jumpPct = 0
		}
	case KeyRight:
		a.jumpBuf = ""
		a.jumpPct += 10
		if a.jumpPct > 100 {
			a.jumpPct = 100
		}
	case KeyDown:
		a.jumpBuf = ""
		a.jumpPct--
		if a.jumpPct < 0 {
			a.jumpPct = 0
		}
	case KeyUp:
		a.jumpBuf = ""
		a.jumpPct++
		if a.jumpPct > 100 {
			a.jumpPct = 100
		}
	case KeyEnter, KeySpace:
		if len(a.pages) > 0 {
			target := a.jumpPct * (len(a.pages) - 1) / 100
			a.pageI = target
			a.saveProgress()
		}
		a.view = viewReader
	case KeyEsc, KeyQ, KeyG:
		a.view = viewReader
	}
}

func (a *App) handleSearchEvent(ev InputEvent) {
	if ev.Key == KeyEsc {
		a.view = viewReader
		return
	}
	if ev.Key == KeyBackspace {
		rs := []rune(a.searchQuery)
		if len(rs) > 0 {
			a.searchQuery = string(rs[:len(rs)-1])
		}
		return
	}
	if ev.Key == KeyEnter {
		if len(a.searchHits) > 0 && a.searchI < len(a.searchHits) {
			hit := a.searchHits[a.searchI]
			a.pageI = FindPageByPara(a.pages, hit.ParaIdx)
			a.saveProgress()
			a.view = viewReader
			return
		}
		if a.searchQuery != "" && a.ensureBookLoaded() {
			a.showLoading("正在搜索...")
			a.searchHits = SearchBook(a.book, a.searchQuery, 40)
			a.searchI = 0
			a.searchSc = 0
			if len(a.searchHits) == 0 {
				a.setToast("未找到匹配内容")
			}
		}
		return
	}
	if len(a.searchHits) > 0 {
		if ev.Key == KeyUp {
			if a.searchI > 0 {
				a.searchI--
			}
			return
		}
		if ev.Key == KeyDown {
			if a.searchI < len(a.searchHits)-1 {
				a.searchI++
			}
			return
		}
	}
	if ev.Ch != 0 && len(a.searchQuery) < 32 {
		a.searchQuery += string(ev.Ch)
		a.searchHits = nil
	}
}

func (a *App) handleImageKey(k Key) {
	switch k {
	case KeyS:
		a.imgFillW = !a.imgFillW
	case KeyEsc, KeyQ, KeyI, KeyEnter, KeySpace:
		a.inlineImg = nil
		a.view = viewReader
	}
}

func (a *App) handleThemeKey(k Key) {
	switch k {
	case KeyUp, KeyLeft, KeyPageUp:
		a.themeI--
		if a.themeI < 0 {
			a.themeI = len(Themes) - 1
		}
		a.cfg.ThemeIdx = a.themeI
	case KeyDown, KeyRight, KeyPageDown:
		a.themeI = (a.themeI + 1) % len(Themes)
		a.cfg.ThemeIdx = a.themeI
	case KeyEnter, KeySpace:
		a.cfg.ThemeIdx = a.themeI
		_ = a.cfg.Save()
		a.view = a.prev
		a.setToast("已应用主题: " + Themes[a.cfg.ThemeIdx].Name)
	case KeyEsc, KeyQ, KeyT:
		a.cfg.ThemeIdx = a.themeOld
		a.view = a.prev
	}
}

func (a *App) render() {
	switch a.view {
	case viewShelf:
		a.renderShelf()
	case viewReader:
		a.renderReader()
	case viewComic:
		a.renderComic()
	case viewTOC:
		a.renderTOC()
	case viewBookmarks:
		a.renderBookmarks()
	case viewThemes:
		a.renderThemes()
	case viewJump:
		a.renderJump()
	case viewSearch:
		a.renderSearch()
	case viewBrightness:
		a.renderBrightness()
	case viewImage:
		a.renderImage()
	case viewUpload:
		a.renderUpload()
	case viewHelp:
		a.renderHelp()
	}
	a.renderToast()
	a.fb.Flush()
}

func (a *App) renderTopBar(title, right string) {
	t := a.theme()
	a.fb.FillRect(0, 0, ScreenW, 18, t.BarBG)
	a.fb.DrawHLine(0, 18, ScreenW, t.Divider)
	a.fe.DrawText(a.fb, 6, 2, title, 0, 12, false, t.Accent)
	if right != "" {
		rw := a.fe.MeasureText(right, 0, 10)
		a.fe.DrawText(a.fb, ScreenW-rw-22, 3, right, 0, 10, false, t.BarFG)
	}
	a.fb.DrawBattery(ScreenW-19, 5, a.batPct, t.BarFG, t.Accent, t.BarBG)
}

func (a *App) renderBottomHint(hint string) {
	t := a.theme()
	a.fb.FillRect(0, ScreenH-15, ScreenW, 15, t.BarBG)
	a.fb.DrawHLine(0, ScreenH-15, ScreenW, t.Divider)
	a.fe.DrawTextClipped(a.fb, 6, ScreenH-13, ScreenW-12, hint, 0, 10, false, t.BarFG)
}

func (a *App) renderShelf() {
	t := a.theme()
	a.fb.Clear(t.BG)
	now := time.Now().Format("15:04")
	a.renderTopBar(fmt.Sprintf("ZeroBook · %d本", len(a.books)), now)

	if len(a.books) == 0 {
		a.fe.DrawText(a.fb, 68, 52, "书架还是空的", 0, 16, false, t.FG)
		a.fe.DrawText(a.fb, 42, 78, "按 U 开启局域网传书（手机拖入即看）", 0, 12, false, t.Muted)
		a.fe.DrawText(a.fb, 56, 98, "或拷贝 TXT/EPUB 到 ~/Books/", 0, 11, false, t.Muted)
		a.renderBottomHint("U传书   R刷新   T主题   H帮助   Q退出")
		return
	}

	const visible = 5
	const rowH = 26
	const startY = 21
	if a.shelfI < a.shelfSc {
		a.shelfSc = a.shelfI
	}
	if a.shelfI >= a.shelfSc+visible {
		a.shelfSc = a.shelfI - visible + 1
	}

	for i := 0; i < visible; i++ {
		idx := a.shelfSc + i
		if idx >= len(a.books) {
			break
		}
		b := a.books[idx]
		st := a.cfg.Books[b.Key]
		y := startY + i*rowH
		selected := idx == a.shelfI
		if selected {
			a.fb.FillRoundRect(4, y, ScreenW-8, rowH-2, 4, t.SelectBG)
		}
		fg := t.FG
		if selected {
			fg = t.SelectFG
		}
		// Cover thumbnail for EPUB, or crisp format badge
		if b.Format == "EPUB" {
			if img, ok := a.covers[b.Key]; ok && img != nil {
				a.fb.DrawImageFit(img, 10, y+2, 18, 22, false, t.BadgeBG)
			} else if !a.coverNone[b.Key] {
				if img, err := DecodeEPUBCover(b.Path); err == nil && img != nil {
					a.covers[b.Key] = img
					a.fb.DrawImageFit(img, 10, y+2, 18, 22, false, t.BadgeBG)
				} else {
					a.coverNone[b.Key] = true
					a.fb.FillRoundRect(9, y+5, 30, 13, 3, t.BadgeBG)
					bw := a.fe.MeasureText(b.Format, 0, 9)
					a.fe.DrawText(a.fb, 9+(30-bw)/2, y+6, b.Format, 0, 9, false, t.BadgeFG)
				}
			} else {
				a.fb.FillRoundRect(9, y+5, 30, 13, 3, t.BadgeBG)
				bw := a.fe.MeasureText(b.Format, 0, 9)
				a.fe.DrawText(a.fb, 9+(30-bw)/2, y+6, b.Format, 0, 9, false, t.BadgeFG)
			}
		} else {
			a.fb.FillRoundRect(9, y+5, 30, 13, 3, t.BadgeBG)
			bw := a.fe.MeasureText(b.Format, 0, 9)
			a.fe.DrawText(a.fb, 9+(30-bw)/2, y+6, b.Format, 0, 9, false, t.BadgeFG)
		}
		// Book title
		a.fe.DrawTextClipped(a.fb, 45, y+4, 210, b.Title, 0, 13, false, fg)
		// Progress text + mini bar
		pctStr := fmt.Sprintf("%.0f%%", st.Progress)
		if st.LastOpened == 0 {
			pctStr = "新"
		}
		pw := a.fe.MeasureText(pctStr, 0, 10)
		a.fe.DrawText(a.fb, ScreenW-pw-12, y+3, pctStr, 0, 10, false, t.Muted)
		barX := ScreenW - 52
		barW := 40
		a.fb.FillRect(barX, y+17, barW, 2, t.TrackBG)
		if st.Progress > 0 {
			fw := int(float64(barW) * st.Progress / 100.0)
			if fw < 2 {
				fw = 2
			}
			a.fb.FillRect(barX, y+17, fw, 2, t.Progress)
		}
	}

	a.renderBottomHint("FX/ZC选择  Enter阅读  U传书  T主题  H帮助  Q退出")
}

func (a *App) hasBookmark(paraIdx int) bool {
	if a.book == nil {
		return false
	}
	for _, bm := range a.cfg.Books[a.book.Meta.Key].Bookmarks {
		if bm.ParaIdx == paraIdx {
			return true
		}
	}
	return false
}

func (a *App) renderReader() {
	t := a.theme()
	a.fb.Clear(t.BG)
	if a.book == nil || len(a.pages) == 0 {
		a.renderBottomHint("按 Esc 返回书架")
		return
	}
	p := a.pages[a.pageI]
	lineH := a.cfg.FontSize + a.cfg.LineGap
	y := readerPadY
	for _, line := range p.Lines {
		if line.Text != "" {
			fg := t.FG
			if line.IsTitle {
				fg = t.Accent
			}
			a.fe.DrawText(a.fb, readerPadX, y, line.Text, a.cfg.FontStyle, a.cfg.FontSize, a.cfg.PixelMode, fg)
		}
		y += lineH
	}

	// Bottom minimalist status bar
	a.fb.FillRect(0, ScreenH-barH, ScreenW, barH, t.BarBG)
	a.fb.DrawHLine(0, ScreenH-barH, ScreenW, t.Divider)

	pct := float64(a.pageI+1) * 100.0 / float64(len(a.pages))
	right := fmt.Sprintf("%d/%d  %.1f%%  %s", a.pageI+1, len(a.pages), pct, time.Now().Format("15:04"))
	rw := a.fe.MeasureText(right, 0, 10)

	leftX := 6
	if a.hasBookmark(p.StartPara) {
		a.fb.FillRoundRect(leftX, ScreenH-10, 5, 5, 2, t.Accent)
		leftX += 9
	}
	maxLeftW := ScreenW - rw - 28 - leftX
	a.fe.DrawTextClipped(a.fb, leftX, ScreenH-13, maxLeftW, p.ChapterName, 0, 10, false, t.BarFG)
	a.fe.DrawText(a.fb, ScreenW-rw-22, ScreenH-13, right, 0, 10, false, t.BarFG)
	a.fb.DrawBattery(ScreenW-19, ScreenH-11, a.batPct, t.BarFG, t.Progress, t.BarBG)

	// Tiny reading progress hairline along very top of status bar
	progW := int(float64(ScreenW) * pct / 100.0)
	if progW > 0 {
		a.fb.FillRect(0, ScreenH-barH, progW, 1, t.Progress)
	}
}

func (a *App) renderTOC() {
	t := a.theme()
	a.fb.Clear(t.BG)
	count := 0
	if a.book != nil {
		count = len(a.book.Chapters)
	}
	a.renderTopBar(fmt.Sprintf("目录 · %d章", count), "")
	const visible = 6
	const rowH = 21
	const startY = 21
	if a.tocI < a.tocSc {
		a.tocSc = a.tocI
	}
	if a.tocI >= a.tocSc+visible {
		a.tocSc = a.tocI - visible + 1
	}
	for i := 0; i < visible; i++ {
		idx := a.tocSc + i
		if idx >= count {
			break
		}
		ch := a.book.Chapters[idx]
		y := startY + i*rowH
		sel := idx == a.tocI
		if sel {
			a.fb.FillRoundRect(4, y, ScreenW-8, rowH-1, 3, t.SelectBG)
		}
		fg := t.FG
		if sel {
			fg = t.SelectFG
		}
		a.fe.DrawTextClipped(a.fb, 10, y+3, ScreenW-20, ch.Title, 0, 12, false, fg)
	}
	a.renderBottomHint("FX选章  ZC快翻  Enter跳转  Esc/D返回")
}

func (a *App) renderBookmarks() {
	t := a.theme()
	a.fb.Clear(t.BG)
	var bms []Bookmark
	if a.book != nil {
		bms = a.cfg.Books[a.book.Meta.Key].Bookmarks
	}
	a.renderTopBar(fmt.Sprintf("书签 · %d条", len(bms)), "")
	if len(bms) == 0 {
		a.fe.DrawText(a.fb, 92, 62, "当前还没有书签", 0, 13, false, t.Muted)
		a.fe.DrawText(a.fb, 66, 86, "按 M 把当前页加入书签", 0, 12, false, t.Muted)
	} else {
		const visible = 5
		const rowH = 24
		const startY = 22
		if a.bmI < a.bmSc {
			a.bmSc = a.bmI
		}
		if a.bmI >= a.bmSc+visible {
			a.bmSc = a.bmI - visible + 1
		}
		for i := 0; i < visible; i++ {
			idx := a.bmSc + i
			if idx >= len(bms) {
				break
			}
			bm := bms[idx]
			y := startY + i*rowH
			sel := idx == a.bmI
			if sel {
				a.fb.FillRoundRect(4, y, ScreenW-8, rowH-2, 3, t.SelectBG)
			}
			fg := t.FG
			if sel {
				fg = t.SelectFG
			}
			pNum := FindPageByPara(a.pages, bm.ParaIdx) + 1
			tag := fmt.Sprintf("P%d", pNum)
			a.fe.DrawText(a.fb, 10, y+5, tag, 0, 11, false, t.Accent)
			a.fe.DrawTextClipped(a.fb, 46, y+4, ScreenW-56, bm.Snippet, 0, 12, false, fg)
		}
	}
	a.renderBottomHint("M新增  Enter跳转  R/Del删除  Esc/B返回")
}

func (a *App) renderThemes() {
	t := a.theme()
	a.fb.Clear(t.BG)
	a.renderTopBar("选择阅读主题", "实时预览")

	startY := 25
	rowH := 28
	for i, th := range Themes {
		y := startY + i*rowH
		sel := i == a.themeI
		if sel {
			a.fb.FillRoundRect(8, y, ScreenW-16, rowH-4, 4, t.SelectBG)
			a.fb.StrokeRect(8, y, ScreenW-16, rowH-4, t.Accent)
		}
		// Color swatch preview card
		a.fb.FillRoundRect(16, y+4, 34, 16, 3, th.BG)
		a.fb.StrokeRect(16, y+4, 34, 16, th.Divider)
		a.fe.DrawText(a.fb, 22, y+5, "Aa", 0, 10, false, th.FG)
		// Accent dot
		a.fb.FillRoundRect(56, y+8, 8, 8, 2, th.Accent)
		// Theme name
		fg := t.FG
		if sel {
			fg = t.SelectFG
		}
		a.fe.DrawText(a.fb, 72, y+5, th.Name, 0, 13, false, fg)
		if i == a.themeOld {
			cur := "当前"
			cw := a.fe.MeasureText(cur, 0, 10)
			a.fe.DrawText(a.fb, ScreenW-cw-18, y+6, cur, 0, 10, false, t.Muted)
		}
	}
	a.renderBottomHint("FX/ZC预览切换  Enter应用  Esc取消")
}

func (a *App) renderUpload() {
	t := a.theme()
	a.fb.Clear(t.BG)
	a.renderTopBar("局域网传书", "运行中")
	url := a.upload.URL()
	cnt, last := a.upload.Stats()

	a.fe.DrawText(a.fb, 18, 30, "用手机或电脑浏览器打开下面地址：", 0, 12, false, t.Muted)
	a.fb.FillRoundRect(16, 52, ScreenW-32, 32, 6, t.SelectBG)
	uw := a.fe.MeasureText(url, 0, 15)
	a.fe.DrawText(a.fb, (ScreenW-uw)/2, 58, url, 0, 15, false, t.Accent)

	a.fe.DrawText(a.fb, 18, 98, fmt.Sprintf("已接收：%d 本  ·  支持16+格式", cnt), 0, 11, false, t.FG)
	if last != "" {
		a.fe.DrawTextClipped(a.fb, 18, 118, ScreenW-36, "最新："+last, 0, 11, false, t.Progress)
	} else {
		a.fe.DrawText(a.fb, 18, 118, "TXT/EPUB/MOBI/PDF/FB2/DOCX/CBZ/CBR", 0, 10, false, t.Muted)
	}
	a.renderBottomHint("按 Esc / Enter 停止服务并返回书架")
}

func (a *App) renderHelp() {
	t := a.theme()
	a.fb.Clear(t.BG)
	a.renderTopBar("快捷键速查", "")
	rows := [][2]string{
		{"C/X/Space  下一页", "Z/F/←↑  上一页"},
		{"D 目录   B 书签", "M 快速加/删书签"},
		{"G 百分比跳转", "/ 全文搜索"},
		{"S 字号 12/14/16", "N 黑体/宋体切换"},
		{"P 1-bit 点阵", "T 主题选择预览"},
		{"L 亮度  I 插图", "A 自动翻页  [ ] 行距"},
	}
	y := 26
	for _, r := range rows {
		a.fe.DrawText(a.fb, 10, y, r[0], 0, 11, false, t.FG)
		a.fe.DrawText(a.fb, 170, y, r[1], 0, 11, false, t.FG)
		y += 20
	}
	a.renderBottomHint("按任意返回键关闭")
}

func (a *App) renderToast() {
	if a.toast == "" {
		return
	}
	t := a.theme()
	tw := a.fe.MeasureText(a.toast, 0, 11)
	w := tw + 20
	h := 22
	x := (ScreenW - w) / 2
	y := ScreenH - barH - h - 6
	a.fb.FillRoundRect(x, y, w, h, 5, t.SelectBG)
	a.fb.StrokeRect(x, y, w, h, t.Accent)
	a.fe.DrawText(a.fb, x+10, y+4, a.toast, 0, 11, false, t.SelectFG)
}

func (a *App) handleComicKey(k Key) {
	if a.comic == nil {
		a.view = viewShelf
		return
	}
	switch k {
	case KeyRight, KeyDown, KeyPageDown, KeySpace, KeyEnter:
		if a.comicI < len(a.comic.Pages)-1 {
			a.comicI++
			a.loadComicPage()
			a.saveComicProgress()
		} else {
			a.setToast("已经是最后一页")
		}
	case KeyLeft, KeyUp, KeyPageUp, KeyBackspace:
		if a.comicI > 0 {
			a.comicI--
			a.loadComicPage()
			a.saveComicProgress()
		} else {
			a.setToast("已经是第一页")
		}
	case KeyHome:
		a.comicI = 0
		a.loadComicPage()
		a.saveComicProgress()
	case KeyEnd:
		a.comicI = len(a.comic.Pages) - 1
		a.loadComicPage()
		a.saveComicProgress()
	case KeyS:
		a.comicFillW = !a.comicFillW
		if a.comicFillW {
			a.setToast("缩放: 铺满宽度")
		} else {
			a.setToast("缩放: 完整显示")
		}
	case KeyT:
		a.openThemePicker()
	case KeyL:
		a.openBrightness()
	case KeyEsc, KeyQ:
		a.saveComicProgress()
		a.comic.Close()
		a.comic = nil
		a.comicImg = nil
		a.refreshBooks()
		a.view = viewShelf
	}
}

func (a *App) renderComic() {
	t := a.theme()
	a.fb.Clear(t.BG)
	if a.comic == nil {
		return
	}
	if a.comicImg != nil {
		a.fb.DrawImageFit(a.comicImg, 0, 0, ScreenW, ScreenH-barH, a.comicFillW, t.BG)
	} else {
		a.fe.DrawText(a.fb, 108, 68, "无法解码此页", 0, 12, false, t.Muted)
	}
	a.fb.FillRect(0, ScreenH-barH, ScreenW, barH, t.BarBG)
	a.fb.DrawHLine(0, ScreenH-barH, ScreenW, t.Divider)
	pct := float64(a.comicI+1) * 100.0 / float64(len(a.comic.Pages))
	right := fmt.Sprintf("%d/%d  %.0f%%  S缩放", a.comicI+1, len(a.comic.Pages), pct)
	rw := a.fe.MeasureText(right, 0, 10)
	a.fe.DrawTextClipped(a.fb, 6, ScreenH-13, ScreenW-rw-28, a.comic.Meta.Title, 0, 10, false, t.BarFG)
	a.fe.DrawText(a.fb, ScreenW-rw-22, ScreenH-13, right, 0, 10, false, t.BarFG)
	a.fb.DrawBattery(ScreenW-19, ScreenH-11, a.batPct, t.BarFG, t.Progress, t.BarBG)
}

func (a *App) renderJump() {
	a.renderReader()
	t := a.theme()
	w, h := 212, 82
	x, y := (ScreenW-w)/2, (ScreenH-h)/2
	a.fb.FillRoundRect(x, y, w, h, 7, t.BarBG)
	a.fb.StrokeRect(x, y, w, h, t.Accent)
	a.fe.DrawText(a.fb, x+12, y+8, "百分比快速跳转", 0, 12, false, t.Accent)
	targetPage := 1
	if len(a.pages) > 0 {
		targetPage = a.jumpPct*(len(a.pages)-1)/100 + 1
	}
	big := fmt.Sprintf("%d%%  (P%d/%d)", a.jumpPct, targetPage, len(a.pages))
	bw := a.fe.MeasureText(big, 0, 15)
	a.fe.DrawText(a.fb, x+(w-bw)/2, y+30, big, 0, 15, false, t.SelectFG)
	// Progress slider bar
	bx, by, bwBar := x+16, y+56, w-32
	a.fb.FillRect(bx, by, bwBar, 4, t.TrackBG)
	fw := bwBar * a.jumpPct / 100
	if fw > 0 {
		a.fb.FillRect(bx, by, fw, 4, t.Progress)
	}
	a.fe.DrawText(a.fb, x+14, y+65, "数字/ZC±10%/FX±1%  Enter跳转", 0, 9, false, t.Muted)
}

func (a *App) renderSearch() {
	t := a.theme()
	a.fb.Clear(t.BG)
	a.renderTopBar("全文搜索", fmt.Sprintf("%d条", len(a.searchHits)))
	a.fb.FillRoundRect(8, 22, ScreenW-16, 22, 4, t.SelectBG)
	a.fb.StrokeRect(8, 22, ScreenW-16, 22, t.Accent)
	qText := a.searchQuery + "_"
	if a.searchQuery == "" {
		qText = "输入关键词后按 Enter 搜索"
	}
	col := t.SelectFG
	if a.searchQuery == "" {
		col = t.Muted
	}
	a.fe.DrawTextClipped(a.fb, 14, 26, ScreenW-28, qText, 0, 12, false, col)

	if len(a.searchHits) > 0 {
		const visible = 4
		const rowH = 24
		startY := 50
		if a.searchI < a.searchSc {
			a.searchSc = a.searchI
		}
		if a.searchI >= a.searchSc+visible {
			a.searchSc = a.searchI - visible + 1
		}
		for i := 0; i < visible; i++ {
			idx := a.searchSc + i
			if idx >= len(a.searchHits) {
				break
			}
			hit := a.searchHits[idx]
			y := startY + i*rowH
			sel := idx == a.searchI
			if sel {
				a.fb.FillRoundRect(6, y, ScreenW-12, rowH-2, 3, t.SelectBG)
			}
			pNum := FindPageByPara(a.pages, hit.ParaIdx) + 1
			a.fe.DrawText(a.fb, 10, y+5, fmt.Sprintf("P%d", pNum), 0, 10, false, t.Accent)
			a.fe.DrawTextClipped(a.fb, 48, y+4, ScreenW-58, hit.Snippet, 0, 11, false, t.FG)
		}
	}
	a.renderBottomHint("Enter搜索/跳转  ↑↓选择  Esc返回")
}

func (a *App) renderBrightness() {
	if a.prev == viewComic {
		a.renderComic()
	} else if a.prev == viewReader {
		a.renderReader()
	} else {
		a.renderShelf()
	}
	t := a.theme()
	w, h := 210, 62
	x, y := (ScreenW-w)/2, (ScreenH-h)/2
	a.fb.FillRoundRect(x, y, w, h, 7, t.BarBG)
	a.fb.StrokeRect(x, y, w, h, t.Accent)
	pct := a.blCur * 100 / a.blMax
	a.fe.DrawText(a.fb, x+12, y+8, fmt.Sprintf("屏幕背光亮度  %d%%", pct), 0, 12, false, t.SelectFG)
	bx, by, barW := x+14, y+32, w-28
	a.fb.FillRect(bx, by, barW, 6, t.TrackBG)
	fw := barW * a.blCur / a.blMax
	if fw > 0 {
		a.fb.FillRect(bx, by, fw, 6, t.Accent)
	}
	a.fe.DrawText(a.fb, x+14, y+44, "Z/X 调暗   C/F 调亮   Enter 关闭", 0, 9, false, t.Muted)
}

func (a *App) renderImage() {
	t := a.theme()
	a.fb.Clear(t.BG)
	if a.inlineImg != nil {
		a.fb.DrawImageFit(a.inlineImg, 0, 0, ScreenW, ScreenH-barH, a.imgFillW, t.BG)
	}
	a.renderBottomHint("S 缩放(完整/铺满宽度)   Esc/I 返回阅读")
}

func ensureSampleBook() {
	dir := booksDir()
	_ = os.MkdirAll(dir, 0755)
}
