package tools

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Pure-Go PresentationML extraction (ticket #177 P2, ADR-0010). Slide order
// comes from ppt/presentation.xml + its .rels (never ZIP or lexical order);
// text comes from DrawingML <a:t> runs in one streaming pass, so arbitrarily
// nested grouped shapes cost no extra allocations. Speaker notes are appended
// under a separator; slides without text are skipped.
const (
	pptxMaxEntryBytes = 8 << 20
	pptxMaxTotalBytes = 64 << 20
	pptxMaxSlides     = 500
	// projectDocMaxFileBytes is the v1 per-file cap (ADR-0010).
	projectDocMaxFileBytes = 32 << 20
)

var pptxSlideFilePattern = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

// extractPPTXParts returns one chunk per non-empty slide. Anchors read
// "slide N of M" with the title shape appended; the title also fills Heading
// so the P3 indexer and read_document stay 1:1.
func extractPPTXParts(path string, maxRunes int) ([]documentPart, error) {
	if info, err := os.Stat(path); err != nil {
		return nil, err
	} else if info.Size() > projectDocMaxFileBytes {
		return nil, fmt.Errorf("presentation exceeds the %d MiB per-file limit", projectDocMaxFileBytes>>20)
	}
	reader, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open PPTX: %w", err)
	}
	defer reader.Close()
	files := make(map[string]*zip.File, len(reader.File))
	var total int64
	for _, entry := range reader.File {
		files[entry.Name] = entry
		total += int64(entry.UncompressedSize64)
	}
	if total > pptxMaxTotalBytes {
		return nil, fmt.Errorf("presentation exceeds the %d MiB unpacked budget", pptxMaxTotalBytes>>20)
	}
	order := pptxSlideOrder(files)
	if len(order) > pptxMaxSlides {
		order = order[:pptxMaxSlides]
	}
	parts := make([]documentPart, 0, len(order))
	for i, name := range order {
		data, err := readZipEntryCapped(files, name)
		if err != nil {
			return nil, err
		}
		slide := parseDrawingML(data, nil)
		if notes := pptxSlideNotes(files, name); notes != "" {
			slide.paras = append(slide.paras, "--- Speaker Notes ---", notes)
		}
		text := strings.TrimSpace(strings.Join(slide.paras, "\n"))
		if text == "" {
			continue
		}
		anchor := fmt.Sprintf("slide %d of %d", i+1, len(order))
		if slide.title != "" {
			anchor += ": " + truncateRunes(slide.title, 80)
		}
		parts = append(parts, documentPart{
			Anchor: anchor, Anchors: []string{anchor},
			Heading: slide.title, Text: capDocumentText(text, maxRunes),
		})
	}
	if len(parts) == 0 {
		return nil, errNoTextLayer
	}
	return parts, nil
}

func truncateRunes(s string, max int) string {
	if runes := []rune(s); len(runes) > max {
		return string(runes[:max])
	}
	return s
}

func readZipEntryCapped(files map[string]*zip.File, name string) ([]byte, error) {
	entry, ok := files[name]
	if !ok {
		return nil, fmt.Errorf("PPTX has no %s", name)
	}
	rc, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, pptxMaxEntryBytes))
}

// pptxSlideOrder resolves presentation order via p:sldIdLst + the
// presentation rels. It falls back to numeric slide order when either part is
// missing (never lexical: slide10 sorts before slide2).
func pptxSlideOrder(files map[string]*zip.File) []string {
	pres, presErr := readZipEntryCapped(files, "ppt/presentation.xml")
	rels, relsErr := readZipEntryCapped(files, "ppt/_rels/presentation.xml.rels")
	if presErr != nil || relsErr != nil {
		return pptxNumericSlideOrder(files)
	}
	targets := map[string]string{}
	decoder := xml.NewDecoder(strings.NewReader(string(rels)))
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Relationship" {
			continue
		}
		var id, typ, target string
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "Id":
				id = attr.Value
			case "Type":
				typ = attr.Value
			case "Target":
				target = attr.Value
			}
		}
		if strings.HasSuffix(typ, "/slide") && id != "" && target != "" {
			targets[id] = path.Clean("ppt/" + strings.TrimPrefix(target, "/"))
		}
	}
	var order []string
	slider := xml.NewDecoder(strings.NewReader(string(pres)))
	for {
		token, err := slider.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "sldId" {
			continue
		}
		var rid string
		for _, attr := range start.Attr {
			if attr.Name.Local == "id" {
				rid = attr.Value
			}
		}
		if target, ok := targets[rid]; ok {
			if _, exists := files[target]; exists {
				order = append(order, target)
			}
		}
	}
	if len(order) == 0 {
		return pptxNumericSlideOrder(files)
	}
	return order
}

func pptxNumericSlideOrder(files map[string]*zip.File) []string {
	type numbered struct {
		name   string
		number int
	}
	var slides []numbered
	for name := range files {
		match := pptxSlideFilePattern.FindStringSubmatch(name)
		if match == nil {
			continue
		}
		number, _ := strconv.Atoi(match[1])
		slides = append(slides, numbered{name: name, number: number})
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].number < slides[j].number })
	order := make([]string, 0, len(slides))
	for _, slide := range slides {
		order = append(order, slide.name)
	}
	return order
}

// pptxSlideNotes extracts the speaker notes linked from a slide's .rels,
// skipping the slide-number and slide-image placeholders.
func pptxSlideNotes(files map[string]*zip.File, slide string) string {
	base := strings.TrimSuffix(path.Base(slide), ".xml")
	relsName := "ppt/slides/_rels/" + base + ".xml.rels"
	rels, err := readZipEntryCapped(files, relsName)
	if err != nil {
		return ""
	}
	target := ""
	decoder := xml.NewDecoder(strings.NewReader(string(rels)))
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Relationship" {
			continue
		}
		var typ, dest string
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "Type":
				typ = attr.Value
			case "Target":
				dest = attr.Value
			}
		}
		if strings.HasSuffix(typ, "/notesSlide") {
			target = dest
			break
		}
	}
	if target == "" {
		return ""
	}
	notes, err := readZipEntryCapped(files, path.Clean("ppt/slides/"+target))
	if err != nil {
		return ""
	}
	parsed := parseDrawingML(notes, map[string]bool{"sldNum": true, "sldImg": true})
	return strings.TrimSpace(strings.Join(parsed.paras, "\n"))
}

// slideText is the parsed text of one slide or notes part.
type slideText struct {
	paras []string
	title string
}

// parseDrawingML streams DrawingML <a:t> runs grouped by <a:p> paragraphs,
// formatting tables as Markdown rows. skipPlaceholders drops the text of
// shapes carrying the named <p:ph> types (speaker-note slide numbers and
// image placeholders carry no speaker text).
func parseDrawingML(raw []byte, skipPlaceholders map[string]bool) slideText {
	var out slideText
	decoder := xml.NewDecoder(strings.NewReader(string(raw)))
	type shapeFlags struct{ title, skipped bool }
	var (
		para      strings.Builder
		titlePart strings.Builder
		inPara    bool
		inT       bool
		tblDepth  int
		curRow    []string
		curCell   *strings.Builder
		shapes    []shapeFlags
	)
	top := func() shapeFlags {
		if len(shapes) == 0 {
			return shapeFlags{}
		}
		return shapes[len(shapes)-1]
	}
	flushPara := func() {
		text := strings.TrimSpace(para.String())
		para.Reset()
		titleText := strings.TrimSpace(titlePart.String())
		titlePart.Reset()
		if text == "" {
			return
		}
		if tblDepth > 0 && curCell != nil {
			if curCell.Len() > 0 {
				curCell.WriteString(" ")
			}
			curCell.WriteString(text)
			return
		}
		out.paras = append(out.paras, text)
		if titleText != "" && out.title == "" {
			out.title = titleText
		}
	}
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch node := token.(type) {
		case xml.StartElement:
			switch node.Name.Local {
			case "sp":
				shapes = append(shapes, shapeFlags{})
			case "ph":
				if len(shapes) == 0 {
					continue
				}
				top := &shapes[len(shapes)-1]
				for _, attr := range node.Attr {
					if attr.Name.Local != "type" {
						continue
					}
					if attr.Value == "title" || attr.Value == "ctrTitle" {
						top.title = true
					}
					if skipPlaceholders[attr.Value] {
						top.skipped = true
					}
				}
			case "p":
				inPara = true
				para.Reset()
				titlePart.Reset()
			case "t":
				inT = true
			case "br":
				if inPara {
					para.WriteString("\n")
				}
			case "tbl":
				tblDepth++
			case "tr":
				curRow = nil
			case "tc":
				curCell = &strings.Builder{}
			}
		case xml.EndElement:
			switch node.Name.Local {
			case "sp":
				if len(shapes) > 0 {
					shapes = shapes[:len(shapes)-1]
				}
			case "t":
				inT = false
			case "p":
				inPara = false
				flushPara()
			case "tbl":
				tblDepth--
			case "tc":
				if curCell != nil {
					curRow = append(curRow, strings.TrimSpace(curCell.String()))
					curCell = nil
				}
			case "tr":
				if len(curRow) > 0 {
					out.paras = append(out.paras, "| "+strings.Join(curRow, " | ")+" |")
					curRow = nil
				}
			}
		case xml.CharData:
			if !inT || !inPara || top().skipped {
				continue
			}
			para.WriteString(string(node))
			if top().title {
				titlePart.WriteString(string(node))
			}
		}
	}
	return out
}
