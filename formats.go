package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// ==================== FB2 / FB2.ZIP ====================

func loadFB2Bytes(meta BookMeta, raw []byte) (*Book, error) {
	text := decodeTextAuto(raw)
	book := &Book{Meta: meta}

	// Extract book title
	reTitle := regexp.MustCompile(`(?is)<book-title[^>]*>(.*?)</book-title>`)
	if m := reTitle.FindStringSubmatch(text); len(m) > 1 {
		t := strings.TrimSpace(reAnyTag.ReplaceAllString(m[1], ""))
		if t != "" {
			book.Meta.Title = t
		}
	}

	// Extract body only (skip binary base64 images)
	bodyText := text
	reBody := regexp.MustCompile(`(?is)<body[^>]*>(.*?)</body>`)
	if m := reBody.FindStringSubmatch(text); len(m) > 1 {
		bodyText = m[1]
	}

	// Mark section titles as chapters
	reSecTitle := regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reP := regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)

	// Simple token scan so chapters align with paragraph indices
	reTok := regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>|<p[^>]*>(.*?)</p>|<empty-line\s*/?>`)
	matches := reTok.FindAllStringSubmatch(bodyText, -1)
	if len(matches) == 0 {
		// Fallback strip
		paras := xhtmlToParagraphs([]byte(bodyText))
		book.Paragraphs = paras
	} else {
		for _, m := range matches {
			if m[1] != "" {
				// title block -> chapter
				tt := strings.TrimSpace(reMultiWS.ReplaceAllString(reAnyTag.ReplaceAllString(m[1], " "), " "))
				tt = strings.TrimSpace(strings.ReplaceAll(tt, "\n", " "))
				if tt != "" {
					book.Chapters = append(book.Chapters, Chapter{Title: tt, ParaIdx: len(book.Paragraphs)})
					book.Paragraphs = append(book.Paragraphs, tt)
				}
			} else if m[2] != "" {
				pp := strings.TrimSpace(reMultiWS.ReplaceAllString(reAnyTag.ReplaceAllString(m[2], ""), " "))
				if pp != "" {
					book.Paragraphs = append(book.Paragraphs, pp)
				}
			}
		}
	}
	_ = reSecTitle
	_ = reP

	if len(book.Paragraphs) == 0 {
		book.Paragraphs = []string{"（FB2 文件未解析到正文）"}
	}
	if len(book.Chapters) == 0 {
		book.Chapters = append(book.Chapters, Chapter{Title: book.Meta.Title, ParaIdx: 0})
	}
	return book, nil
}

func loadFB2(meta BookMeta) (*Book, error) {
	raw, err := readFileAll(meta.Path)
	if err != nil {
		return nil, err
	}
	return loadFB2Bytes(meta, raw)
}

func loadFB2Zip(meta BookMeta) (*Book, error) {
	zr, err := zip.OpenReader(meta.Path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.HasSuffix(strings.ToLower(f.Name), ".fb2") {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			raw, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				return nil, err
			}
			return loadFB2Bytes(meta, raw)
		}
	}
	return nil, fmt.Errorf("压缩包内未找到 .fb2 文件")
}

// ==================== HTML / HTM / XHTML ====================

func loadHTML(meta BookMeta) (*Book, error) {
	raw, err := readFileAll(meta.Path)
	if err != nil {
		return nil, err
	}
	s := decodeTextAuto(raw)
	book := &Book{Meta: meta}
	reTitle := regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	if m := reTitle.FindStringSubmatch(s); len(m) > 1 {
		t := strings.TrimSpace(reAnyTag.ReplaceAllString(m[1], ""))
		if t != "" {
			book.Meta.Title = t
		}
	}
	paras := xhtmlToParagraphs(raw)
	for i, p := range paras {
		if reChapterZH.MatchString(p) && len([]rune(p)) <= 40 {
			book.Chapters = append(book.Chapters, Chapter{Title: p, ParaIdx: i})
		}
	}
	book.Paragraphs = paras
	if len(book.Paragraphs) == 0 {
		book.Paragraphs = []string{"（HTML 未解析到正文文本）"}
	}
	if len(book.Chapters) == 0 {
		book.Chapters = append(book.Chapters, Chapter{Title: book.Meta.Title, ParaIdx: 0})
	}
	return book, nil
}

// ==================== DOCX (Word XML) ====================

func loadDOCX(meta BookMeta) (*Book, error) {
	zr, err := zip.OpenReader(meta.Path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var docFile *zip.File
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "word/document.xml") {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return nil, fmt.Errorf("DOCX 缺少 word/document.xml")
	}
	rc, err := docFile.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	book := &Book{Meta: meta}
	var cur strings.Builder
	inP := false
	inT := false
	isHeading := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "p":
				inP = true
				isHeading = false
				cur.Reset()
			case "t":
				inT = true
			case "br":
				if inP {
					cur.WriteByte('\n')
				}
			case "pStyle":
				for _, a := range el.Attr {
					if a.Name.Local == "val" && strings.Contains(strings.ToLower(a.Value), "heading") {
						isHeading = true
					}
				}
			}
		case xml.CharData:
			if inP && inT {
				cur.Write(el)
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "t":
				inT = false
			case "p":
				inP = false
				txt := strings.TrimSpace(cur.String())
				if txt == "" {
					continue
				}
				for _, line := range strings.Split(txt, "\n") {
					line = strings.TrimSpace(line)
					if line == "" {
						continue
					}
					if (isHeading || reChapterZH.MatchString(line)) && len([]rune(line)) <= 45 {
						book.Chapters = append(book.Chapters, Chapter{Title: line, ParaIdx: len(book.Paragraphs)})
					}
					book.Paragraphs = append(book.Paragraphs, line)
				}
			}
		}
	}
	if len(book.Paragraphs) == 0 {
		book.Paragraphs = []string{"（DOCX 未解析到文字）"}
	}
	if len(book.Chapters) == 0 {
		book.Chapters = append(book.Chapters, Chapter{Title: book.Meta.Title, ParaIdx: 0})
	}
	return book, nil
}

// ==================== RTF ====================

func loadRTF(meta BookMeta) (*Book, error) {
	raw, err := readFileAll(meta.Path)
	if err != nil {
		return nil, err
	}
	// Pure-Go RTF text extractor supporting \uN? Unicode (UTF-16), \par, and hex escapes
	var out strings.Builder
	var hexBuf []byte
	flushHex := func() {
		if len(hexBuf) > 0 {
			out.WriteString(decodeTextAuto(hexBuf))
			hexBuf = hexBuf[:0]
		}
	}
	var utf16Pending []uint16
	flushUTF16 := func() {
		if len(utf16Pending) > 0 {
			for _, r := range utf16.Decode(utf16Pending) {
				out.WriteRune(r)
			}
			utf16Pending = utf16Pending[:0]
		}
	}
	depth := 0
	skipDepth := -1
	i := 0
	n := len(raw)
	for i < n {
		ch := raw[i]
		if ch == '{' {
			flushHex()
			flushUTF16()
			depth++
			i++
			continue
		}
		if ch == '}' {
			flushHex()
			flushUTF16()
			if skipDepth == depth {
				skipDepth = -1
			}
			depth--
			i++
			continue
		}
		if ch == '\\' {
			i++
			if i >= n {
				break
			}
			next := raw[i]
			if next == '\\' || next == '{' || next == '}' {
				flushHex()
				flushUTF16()
				if skipDepth < 0 {
					out.WriteByte(next)
				}
				i++
				continue
			}
			if next == '\'' && i+2 < n {
				flushUTF16()
				b, err := strconv.ParseUint(string(raw[i+1:i+3]), 16, 8)
				if err == nil && skipDepth < 0 {
					hexBuf = append(hexBuf, byte(b))
				}
				i += 3
				continue
			}
			if next == '\n' || next == '\r' {
				flushHex()
				flushUTF16()
				if skipDepth < 0 {
					out.WriteByte('\n')
				}
				i++
				continue
			}
			// Control word
			j := i
			for j < n && ((raw[j] >= 'a' && raw[j] <= 'z') || (raw[j] >= 'A' && raw[j] <= 'Z')) {
				j++
			}
			word := string(raw[i:j])
			i = j
			neg := false
			if i < n && raw[i] == '-' {
				neg = true
				i++
			}
			k := i
			for k < n && raw[k] >= '0' && raw[k] <= '9' {
				k++
			}
			numStr := string(raw[i:k])
			i = k
			if i < n && raw[i] == ' ' {
				i++
			}
			if word == "u" && numStr != "" {
				flushHex()
				val, _ := strconv.Atoi(numStr)
				if neg {
					val = -val
				}
				if val < 0 {
					val += 65536
				}
				if skipDepth < 0 {
					utf16Pending = append(utf16Pending, uint16(val))
				}
				// Skip fallback char (usually '?')
				if i < n && raw[i] != '\\' && raw[i] != '{' && raw[i] != '}' {
					i++
				}
				continue
			}
			flushHex()
			flushUTF16()
			switch word {
			case "fonttbl", "colortbl", "stylesheet", "info", "pict", "object", "header", "footer":
				if skipDepth < 0 {
					skipDepth = depth
				}
			case "par", "line":
				if skipDepth < 0 {
					out.WriteByte('\n')
				}
			case "tab":
				if skipDepth < 0 {
					out.WriteByte('\t')
				}
			}
			continue
		}
		if ch == '\r' || ch == '\n' {
			i++
			continue
		}
		if skipDepth < 0 {
			flushHex()
			flushUTF16()
			out.WriteByte(ch)
		}
		i++
	}
	flushHex()
	flushUTF16()

	book := &Book{Meta: meta}
	for _, l := range strings.Split(out.String(), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if reChapterZH.MatchString(l) && len([]rune(l)) <= 40 {
			book.Chapters = append(book.Chapters, Chapter{Title: l, ParaIdx: len(book.Paragraphs)})
		}
		book.Paragraphs = append(book.Paragraphs, l)
	}
	if len(book.Paragraphs) == 0 {
		book.Paragraphs = []string{"（RTF 未解析到正文）"}
	}
	if len(book.Chapters) == 0 {
		book.Chapters = append(book.Chapters, Chapter{Title: book.Meta.Title, ParaIdx: 0})
	}
	return book, nil
}

// ==================== PDF (via Poppler pdftotext) ====================

func loadPDF(meta BookMeta) (*Book, error) {
	book := &Book{Meta: meta}
	// Try pdfinfo for title
	if out, err := exec.Command("pdfinfo", meta.Path).Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "Title:") {
				t := strings.TrimSpace(strings.TrimPrefix(line, "Title:"))
				if t != "" {
					book.Meta.Title = t
				}
			}
		}
	}
	cmd := exec.Command("pdftotext", "-enc", "UTF-8", "-nopgbrk", meta.Path, "-")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("PDF 提取失败（需 pdftotext）: %w", err)
	}
	text := strings.ReplaceAll(string(out), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if reChapterZH.MatchString(l) && len([]rune(l)) <= 40 {
			book.Chapters = append(book.Chapters, Chapter{Title: l, ParaIdx: len(book.Paragraphs)})
		}
		book.Paragraphs = append(book.Paragraphs, l)
	}
	if len(book.Paragraphs) == 0 {
		book.Paragraphs = []string{"（该 PDF 可能是纯扫描图片，未提取到文字）"}
	}
	if len(book.Chapters) == 0 {
		book.Chapters = append(book.Chapters, Chapter{Title: book.Meta.Title, ParaIdx: 0})
	}
	return book, nil
}

// ==================== MOBI / AZW / AZW3 / PRC ====================

func palmDocDecompress(src []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(src) * 2)
	i := 0
	n := len(src)
	for i < n {
		c := src[i]
		i++
		if c == 0x00 || (c >= 0x09 && c <= 0x7F) {
			out.WriteByte(c)
		} else if c >= 0x01 && c <= 0x08 {
			cnt := int(c)
			if i+cnt > n {
				cnt = n - i
			}
			out.Write(src[i : i+cnt])
			i += cnt
		} else if c >= 0x80 && c <= 0xBF {
			if i >= n {
				break
			}
			next := src[i]
			i++
			pair := (uint16(c) << 8) | uint16(next)
			dist := int((pair >> 3) & 0x07FF)
			length := int(pair&0x07) + 3
			if dist == 0 || dist > out.Len() {
				continue
			}
			cur := out.Bytes()
			for j := 0; j < length; j++ {
				out.WriteByte(cur[len(cur)-dist])
				cur = out.Bytes()
			}
		} else if c >= 0xC0 {
			out.WriteByte(' ')
			out.WriteByte(c ^ 0x80)
		}
	}
	return out.Bytes()
}

func loadMOBI(meta BookMeta) (*Book, error) {
	raw, err := readFileAll(meta.Path)
	if err != nil {
		return nil, err
	}
	if len(raw) < 78 {
		return nil, fmt.Errorf("MOBI 文件过小或已损坏")
	}
	numRec := int(binary.BigEndian.Uint16(raw[76:78]))
	if numRec < 2 || 78+numRec*8 > len(raw) {
		return nil, fmt.Errorf("无效的 PDB/MOBI 记录表")
	}
	offsets := make([]int, numRec)
	for i := 0; i < numRec; i++ {
		offsets[i] = int(binary.BigEndian.Uint32(raw[78+i*8 : 78+i*8+4]))
	}
	rec0End := offsets[1]
	if rec0End > len(raw) || offsets[0] >= rec0End || rec0End-offsets[0] < 16 {
		return nil, fmt.Errorf("MOBI Header 异常")
	}
	rec0 := raw[offsets[0]:rec0End]
	comp := binary.BigEndian.Uint16(rec0[0:2])
	textRecCount := int(binary.BigEndian.Uint16(rec0[8:10]))
	enc := binary.BigEndian.Uint16(rec0[12:14])
	if enc != 0 {
		return nil, fmt.Errorf("该电子书可能带有 DRM 加密，暂不支持")
	}

	book := &Book{Meta: meta}
	// Try reading MOBI full title
	if len(rec0) > 92 && string(rec0[16:20]) == "MOBI" {
		fullNameOff := int(binary.BigEndian.Uint32(rec0[84:88]))
		fullNameLen := int(binary.BigEndian.Uint32(rec0[88:92]))
		if fullNameOff > 0 && fullNameLen > 0 && fullNameOff+fullNameLen <= len(rec0) {
			t := strings.TrimSpace(decodeTextAuto(rec0[fullNameOff : fullNameOff+fullNameLen]))
			if t != "" {
				book.Meta.Title = t
			}
		}
	}

	if textRecCount <= 0 || textRecCount >= numRec {
		textRecCount = numRec - 1
	}
	var all bytes.Buffer
	for i := 1; i <= textRecCount && i < numRec; i++ {
		start := offsets[i]
		end := len(raw)
		if i+1 < numRec {
			end = offsets[i+1]
		}
		if start < 0 || end > len(raw) || start >= end {
			continue
		}
		chunk := raw[start:end]
		if comp == 2 {
			chunk = palmDocDecompress(chunk)
		} else if comp != 1 {
			return nil, fmt.Errorf("不支持的 MOBI 压缩类型 (%d)", comp)
		}
		all.Write(chunk)
	}

	paras := xhtmlToParagraphs(all.Bytes())
	for i, p := range paras {
		if reChapterZH.MatchString(p) && len([]rune(p)) <= 40 {
			book.Chapters = append(book.Chapters, Chapter{Title: p, ParaIdx: i})
		}
	}
	book.Paragraphs = paras
	if len(book.Paragraphs) == 0 {
		book.Paragraphs = []string{"（MOBI/AZW 未解析到正文文本）"}
	}
	if len(book.Chapters) == 0 {
		book.Chapters = append(book.Chapters, Chapter{Title: book.Meta.Title, ParaIdx: 0})
	}
	return book, nil
}
