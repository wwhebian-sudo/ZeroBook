package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"image"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

type BookMeta struct {
	Key    string // filename relative to Books dir
	Path   string
	Title  string
	Format string // "TXT", "EPUB", "MD"
	Size   int64
}

type Chapter struct {
	Title   string
	ParaIdx int
}

type Book struct {
	Meta       BookMeta
	Paragraphs []string
	Chapters   []Chapter
	CoverPath  string // zip entry path inside EPUB, if any
}

type SearchHit struct {
	ParaIdx int
	Snippet string
}

type PageLine struct {
	Text    string
	IsTitle bool
	ParaIdx int
	ImgPath string // non-empty for inline EPUB images
}

type Page struct {
	Lines       []PageLine
	StartPara   int
	StartOffset int // line offset within page
	ChapterName string
	ImgPath     string // first inline image on this page (for pressing I)
}

var (
	reChapterZH = regexp.MustCompile(`^\s*(第[零一二三四五六七八九十百千万两\d]+[章节回卷集篇部][^\n]{0,32}|序章|序言|楔子|引子|尾声|后记|番外[^\n]{0,20}|Chapter\s+\d+[^\n]{0,32})\s*$`)
	reTags      = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reImgTag    = regexp.MustCompile(`(?i)<(?:img|image)\b[^>]*(?:src|href)=["']([^"']+)["'][^>]*>`)
	reBlockEnd  = regexp.MustCompile(`(?i)</?(p|div|h[1-6]|li|tr|blockquote|section|article|br)\b[^>]*>`)
	reAnyTag    = regexp.MustCompile(`(?s)<[^>]*>`)
	reMultiWS   = regexp.MustCompile(`[ \t\r\f]+`)
)

func readFileAll(p string) ([]byte, error) {
	return os.ReadFile(p)
}

func detectFormat(name string) (format string, title string, ok bool) {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".fb2.zip") {
		return "FB2Z", name[:len(name)-len(".fb2.zip")], true
	}
	ext := strings.ToLower(filepath.Ext(name))
	title = strings.TrimSuffix(name, filepath.Ext(name))
	switch ext {
	case ".txt", ".text":
		return "TXT", title, true
	case ".md", ".markdown":
		return "MD", title, true
	case ".rst":
		return "RST", title, true
	case ".log":
		return "LOG", title, true
	case ".epub":
		return "EPUB", title, true
	case ".fb2":
		return "FB2", title, true
	case ".html", ".htm", ".xhtml":
		return "HTML", title, true
	case ".docx":
		return "DOCX", title, true
	case ".rtf":
		return "RTF", title, true
	case ".pdf":
		return "PDF", title, true
	case ".mobi":
		return "MOBI", title, true
	case ".azw":
		return "AZW", title, true
	case ".azw3":
		return "AZW3", title, true
	case ".prc":
		return "PRC", title, true
	case ".cbz":
		return "CBZ", title, true
	case ".cbr":
		return "CBR", title, true
	case ".zip":
		return "ZIP", title, true
	case ".7z":
		return "7Z", title, true
	case ".rar":
		return "RAR", title, true
	default:
		return "", "", false
	}
}

func isComicFormat(format string) bool {
	switch format {
	case "CBZ", "CBR", "ZIP", "7Z", "RAR":
		return true
	}
	return false
}

func ScanBooks(dir string) ([]BookMeta, error) {
	_ = os.MkdirAll(dir, 0755)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var list []BookMeta
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		fmtStr, title, ok := detectFormat(name)
		if !ok {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, BookMeta{
			Key:    name,
			Path:   filepath.Join(dir, name),
			Title:  title,
			Format: fmtStr,
			Size:   info.Size(),
		})
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Title) < strings.ToLower(list[j].Title)
	})
	return list, nil
}

func decodeTextAuto(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	// Strip UTF-8 BOM
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return string(raw[3:])
	}
	if utf8.Valid(raw) {
		return string(raw)
	}
	// Fallback to GB18030 (superset of GBK & GB2312)
	reader := transform.NewReader(bytes.NewReader(raw), simplifiedchinese.GB18030.NewDecoder())
	dec, err := io.ReadAll(reader)
	if err != nil {
		return string(raw)
	}
	return string(dec)
}

func LoadBook(meta BookMeta) (*Book, error) {
	switch meta.Format {
	case "EPUB":
		return loadEPUB(meta)
	case "FB2":
		return loadFB2(meta)
	case "FB2Z":
		return loadFB2Zip(meta)
	case "HTML":
		return loadHTML(meta)
	case "DOCX":
		return loadDOCX(meta)
	case "RTF":
		return loadRTF(meta)
	case "PDF":
		return loadPDF(meta)
	case "MOBI", "AZW", "AZW3", "PRC":
		return loadMOBI(meta)
	default:
		return loadTXT(meta)
	}
}

func loadTXT(meta BookMeta) (*Book, error) {
	raw, err := os.ReadFile(meta.Path)
	if err != nil {
		return nil, err
	}
	text := decodeTextAuto(raw)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	rawLines := strings.Split(text, "\n")

	book := &Book{Meta: meta}
	emptyRun := 0
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		trimmed = strings.TrimLeft(trimmed, "\u3000")
		trimmed = strings.TrimSpace(trimmed)
		if trimmed == "" {
			emptyRun++
			continue
		}
		emptyRun = 0
		if reChapterZH.MatchString(trimmed) && len([]rune(trimmed)) <= 40 {
			book.Chapters = append(book.Chapters, Chapter{
				Title:   trimmed,
				ParaIdx: len(book.Paragraphs),
			})
		}
		book.Paragraphs = append(book.Paragraphs, trimmed)
	}
	if emptyRun < 0 {
		_ = emptyRun
	}
	if len(book.Paragraphs) == 0 {
		book.Paragraphs = []string{"（文件内容为空）"}
	}
	if len(book.Chapters) == 0 {
		book.Chapters = append(book.Chapters, Chapter{Title: meta.Title, ParaIdx: 0})
	}
	return book, nil
}

// EPUB XML structs
type epubContainer struct {
	Rootfiles []struct {
		FullPath string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}

type epubOPF struct {
	Metadata struct {
		Title string `xml:"title"`
		Metas []struct {
			Name    string `xml:"name,attr"`
			Content string `xml:"content,attr"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest struct {
		Items []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			MediaType  string `xml:"media-type,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		Toc      string `xml:"toc,attr"`
		Itemrefs []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

type ncxNav struct {
	NavMap struct {
		Points []ncxPoint `xml:"navPoint"`
	} `xml:"navMap"`
}

type ncxPoint struct {
	Label struct {
		Text string `xml:"text"`
	} `xml:"navLabel"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []ncxPoint `xml:"navPoint"`
}

func flattenNCX(pts []ncxPoint, baseDir string, out map[string]string) {
	for _, p := range pts {
		src := p.Content.Src
		if i := strings.IndexByte(src, '#'); i >= 0 {
			src = src[:i]
		}
		if src != "" && p.Label.Text != "" {
			full := path.Clean(path.Join(baseDir, src))
			if _, exists := out[full]; !exists {
				out[full] = strings.TrimSpace(p.Label.Text)
			}
		}
		if len(p.Children) > 0 {
			flattenNCX(p.Children, baseDir, out)
		}
	}
}

func readZipFile(files map[string]*zip.File, name string) ([]byte, error) {
	name = path.Clean(strings.TrimPrefix(name, "/"))
	zf, ok := files[name]
	if !ok {
		// case-insensitive fallback
		lower := strings.ToLower(name)
		for k, v := range files {
			if strings.ToLower(k) == lower {
				zf = v
				ok = true
				break
			}
		}
	}
	if !ok {
		return nil, fmt.Errorf("missing zip entry: %s", name)
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func xhtmlToParagraphs(raw []byte) []string {
	return xhtmlToParagraphsWithBase(raw, "")
}

func xhtmlToParagraphsWithBase(raw []byte, baseDir string) []string {
	s := decodeTextAuto(raw)
	s = reTags.ReplaceAllString(s, " ")
	if baseDir != "" {
		s = reImgTag.ReplaceAllStringFunc(s, func(tag string) string {
			m := reImgTag.FindStringSubmatch(tag)
			if len(m) > 1 {
				src := strings.TrimSpace(m[1])
				if src != "" && !strings.HasPrefix(src, "http") && !strings.HasPrefix(src, "data:") {
					full := path.Clean(path.Join(baseDir, src))
					return "\n[[IMG:" + full + "]]\n"
				}
			}
			return ""
		})
	}
	s = reBlockEnd.ReplaceAllString(s, "\n")
	s = reAnyTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	var paras []string
	for _, l := range lines {
		l = reMultiWS.ReplaceAllString(l, " ")
		l = strings.TrimSpace(strings.TrimLeft(l, "\u3000"))
		if l == "" {
			continue
		}
		paras = append(paras, l)
	}
	return paras
}

func DecodeEPUBImage(epubPath, entryPath string) (image.Image, error) {
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[path.Clean(strings.TrimPrefix(f.Name, "/"))] = f
	}
	raw, err := readZipFile(files, entryPath)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	return img, err
}

func DecodeEPUBCover(epubPath string) (image.Image, error) {
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[path.Clean(strings.TrimPrefix(f.Name, "/"))] = f
	}
	contBytes, err := readZipFile(files, "META-INF/container.xml")
	if err != nil {
		return nil, err
	}
	var cont epubContainer
	if err := xml.Unmarshal(contBytes, &cont); err != nil || len(cont.Rootfiles) == 0 {
		return nil, fmt.Errorf("invalid container.xml")
	}
	opfPath := path.Clean(cont.Rootfiles[0].FullPath)
	opfDir := path.Dir(opfPath)
	if opfDir == "." {
		opfDir = ""
	}
	opfBytes, err := readZipFile(files, opfPath)
	if err != nil {
		return nil, err
	}
	var opf epubOPF
	if err := xml.Unmarshal(opfBytes, &opf); err != nil {
		return nil, err
	}
	coverID := ""
	for _, m := range opf.Metadata.Metas {
		if strings.EqualFold(m.Name, "cover") && m.Content != "" {
			coverID = m.Content
			break
		}
	}
	coverPath := ""
	for _, it := range opf.Manifest.Items {
		if strings.Contains(strings.ToLower(it.Properties), "cover-image") {
			coverPath = path.Clean(path.Join(opfDir, it.Href))
			break
		}
		if coverID != "" && it.ID == coverID {
			coverPath = path.Clean(path.Join(opfDir, it.Href))
		}
	}
	if coverPath == "" {
		for _, it := range opf.Manifest.Items {
			if strings.HasPrefix(it.MediaType, "image/") && strings.Contains(strings.ToLower(it.Href), "cover") {
				coverPath = path.Clean(path.Join(opfDir, it.Href))
				break
			}
		}
	}
	if coverPath == "" {
		return nil, fmt.Errorf("no cover")
	}
	raw, err := readZipFile(files, coverPath)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	return img, err
}

func loadEPUB(meta BookMeta) (*Book, error) {
	zr, err := zip.OpenReader(meta.Path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[path.Clean(strings.TrimPrefix(f.Name, "/"))] = f
	}

	contBytes, err := readZipFile(files, "META-INF/container.xml")
	if err != nil {
		return nil, err
	}
	var cont epubContainer
	if err := xml.Unmarshal(contBytes, &cont); err != nil || len(cont.Rootfiles) == 0 {
		return nil, fmt.Errorf("invalid container.xml")
	}
	opfPath := path.Clean(cont.Rootfiles[0].FullPath)
	opfDir := path.Dir(opfPath)
	if opfDir == "." {
		opfDir = ""
	}
	opfBytes, err := readZipFile(files, opfPath)
	if err != nil {
		return nil, err
	}
	var opf epubOPF
	if err := xml.Unmarshal(opfBytes, &opf); err != nil {
		return nil, err
	}

	book := &Book{Meta: meta}
	if t := strings.TrimSpace(opf.Metadata.Title); t != "" {
		book.Meta.Title = t
	}

	manifest := make(map[string]string, len(opf.Manifest.Items))
	ncxPath := ""
	for _, it := range opf.Manifest.Items {
		full := path.Clean(path.Join(opfDir, it.Href))
		manifest[it.ID] = full
		if it.ID == opf.Spine.Toc || strings.Contains(it.MediaType, "dtbncx") {
			ncxPath = full
		}
	}

	tocTitles := make(map[string]string)
	if ncxPath != "" {
		if ncxBytes, err := readZipFile(files, ncxPath); err == nil {
			var ncx ncxNav
			if xml.Unmarshal(ncxBytes, &ncx) == nil {
				ncxDir := path.Dir(ncxPath)
				if ncxDir == "." {
					ncxDir = ""
				}
				flattenNCX(ncx.NavMap.Points, ncxDir, tocTitles)
			}
		}
	}

	for _, ref := range opf.Spine.Itemrefs {
		href, ok := manifest[ref.IDRef]
		if !ok {
			continue
		}
		lower := strings.ToLower(href)
		if !strings.HasSuffix(lower, ".xhtml") && !strings.HasSuffix(lower, ".html") && !strings.HasSuffix(lower, ".htm") {
			continue
		}
		raw, err := readZipFile(files, href)
		if err != nil {
			continue
		}
		chDir := path.Dir(href)
		if chDir == "." {
			chDir = ""
		}
		paras := xhtmlToParagraphsWithBase(raw, chDir)
		if len(paras) == 0 {
			continue
		}
		if title, ok := tocTitles[href]; ok {
			book.Chapters = append(book.Chapters, Chapter{
				Title:   title,
				ParaIdx: len(book.Paragraphs),
			})
		} else if reChapterZH.MatchString(paras[0]) && len([]rune(paras[0])) <= 40 {
			book.Chapters = append(book.Chapters, Chapter{
				Title:   paras[0],
				ParaIdx: len(book.Paragraphs),
			})
		}
		book.Paragraphs = append(book.Paragraphs, paras...)
	}

	if len(book.Paragraphs) == 0 {
		book.Paragraphs = []string{"（EPUB 未解析到正文文本）"}
	}
	if len(book.Chapters) == 0 {
		book.Chapters = append(book.Chapters, Chapter{Title: book.Meta.Title, ParaIdx: 0})
	}
	return book, nil
}

func (b *Book) ChapterAt(paraIdx int) string {
	name := b.Meta.Title
	for _, ch := range b.Chapters {
		if ch.ParaIdx <= paraIdx {
			name = ch.Title
		} else {
			break
		}
	}
	return name
}

// Punctuation line-start / line-end prohibition (中文避头尾)
func isNoLineStart(r rune) bool {
	switch r {
	case '，', '。', '！', '？', '；', '：', '、', '”', '’', '）', '】', '》', '」', '』', '—', '…',
		',', '.', '!', '?', ';', ':', ')', ']', '}', '·':
		return true
	}
	return false
}

func isNoLineEnd(r rune) bool {
	switch r {
	case '“', '‘', '（', '【', '《', '「', '『', '(', '[', '{':
		return true
	}
	return false
}

// Paginate breaks the book into screen-sized pages using exact font metrics.
func Paginate(b *Book, fe *FontEngine, style, size, lineGap, areaW, areaH int) []Page {
	lineH := size + lineGap
	if lineH < size+2 {
		lineH = size + 2
	}
	maxLines := areaH / lineH
	if maxLines < 1 {
		maxLines = 1
	}

	chapterSet := make(map[int]bool, len(b.Chapters))
	for _, ch := range b.Chapters {
		chapterSet[ch.ParaIdx] = true
	}

	fm := fe.NewMeasurer(style, size)
	indent := "\u3000\u3000"
	indentW := fm.Measure(indent)

	var allLines []PageLine
	for pi, para := range b.Paragraphs {
		if strings.HasPrefix(para, "[[IMG:") && strings.HasSuffix(para, "]]") {
			imgPath := strings.TrimSuffix(strings.TrimPrefix(para, "[[IMG:"), "]]")
			allLines = append(allLines, PageLine{
				Text:    "[插图 · 按 I 全屏查看]",
				IsTitle: true,
				ParaIdx: pi,
				ImgPath: imgPath,
			})
			continue
		}
		isTitle := chapterSet[pi] && len([]rune(para)) <= 40 && len(b.Chapters) > 1
		if isTitle && len(allLines) > 0 && !allLines[len(allLines)-1].IsTitle {
			// Subtle spacer before chapter title
			if len(allLines)%maxLines != 0 {
				allLines = append(allLines, PageLine{Text: "", ParaIdx: pi})
			}
		}
		prefix := ""
		firstW := 0
		if !isTitle {
			prefix = indent
			firstW = indentW
		}
		runes := []rune(para)
		if len(runes) == 0 {
			continue
		}
		pos := 0
		firstLine := true
		for pos < len(runes) {
			curW := 0
			linePrefix := ""
			if firstLine {
				curW = firstW
				linePrefix = prefix
				firstLine = false
			}
			end := pos
			for end < len(runes) {
				rw := fm.Advance(runes[end])
				if curW+rw > areaW && end > pos {
					break
				}
				curW += rw
				end++
			}
			// 避头尾调整
			if end < len(runes) && end-pos > 2 {
				if isNoLineStart(runes[end]) {
					// Pull one char back if not ending with opening punct
					end--
				} else if isNoLineEnd(runes[end-1]) {
					end--
				}
			}
			text := linePrefix + string(runes[pos:end])
			allLines = append(allLines, PageLine{
				Text:    text,
				IsTitle: isTitle,
				ParaIdx: pi,
			})
			pos = end
		}
	}

	if len(allLines) == 0 {
		return []Page{{Lines: []PageLine{{Text: "（无内容）"}}, ChapterName: b.Meta.Title}}
	}

	var pages []Page
	for i := 0; i < len(allLines); i += maxLines {
		end := i + maxLines
		if end > len(allLines) {
			end = len(allLines)
		}
		startPara := allLines[i].ParaIdx
		pageImg := ""
		for _, ln := range allLines[i:end] {
			if ln.ImgPath != "" {
				pageImg = ln.ImgPath
				break
			}
		}
		pages = append(pages, Page{
			Lines:       allLines[i:end],
			StartPara:   startPara,
			ChapterName: b.ChapterAt(startPara),
			ImgPath:     pageImg,
		})
	}
	return pages
}

func SearchBook(b *Book, query string, maxHits int) []SearchHit {
	q := strings.ToLower(strings.TrimSpace(query))
	if b == nil || q == "" {
		return nil
	}
	var hits []SearchHit
	for i, p := range b.Paragraphs {
		if strings.HasPrefix(p, "[[IMG:") {
			continue
		}
		lp := strings.ToLower(p)
		if idx := strings.Index(lp, q); idx >= 0 {
			rs := []rune(p)
			start := 0
			if len(rs) > 26 {
				bytePrefix := len([]rune(p[:idx]))
				start = bytePrefix - 4
				if start < 0 {
					start = 0
				}
			}
			snip := string(rs[start:])
			hits = append(hits, SearchHit{ParaIdx: i, Snippet: snip})
			if len(hits) >= maxHits {
				break
			}
		}
	}
	return hits
}

func FindPageByPara(pages []Page, paraIdx int) int {
	best := 0
	for i, p := range pages {
		if p.StartPara <= paraIdx {
			best = i
		} else {
			break
		}
	}
	return best
}
