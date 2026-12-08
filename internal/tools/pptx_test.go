package tools

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
)

// --- Generated PPTX fixtures (no binaries committed) -------------------------

type pptxSlideFixture struct {
	title    string
	paras    []string
	grouped  []string // paragraphs inside a nested p:grpSp
	table    [][]string
	notes    []string
	noteNums []string // placeholder texts that must be skipped (sldNum)
}

func pptxEscape(s string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return s
	}
	return b.String()
}

func pptxShape(titlePH bool, paras ...string) string {
	ph := ""
	if titlePH {
		ph = `<p:nvPr><p:ph type="title"/></p:nvPr>`
	}
	var b strings.Builder
	b.WriteString(`<p:sp><p:nvSpPr><p:cNvPr id="2" name="shape"/>` + ph + `</p:nvSpPr><p:txBody>`)
	for _, para := range paras {
		fmt.Fprintf(&b, `<a:p><a:r><a:t>%s</a:t></a:r></a:p>`, pptxEscape(para))
	}
	b.WriteString(`</p:txBody></p:sp>`)
	return b.String()
}

func pptxSlideXML(fix pptxSlideFixture) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" ` +
		`xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">` +
		`<p:cSld><p:spTree>`)
	if fix.title != "" {
		b.WriteString(pptxShape(true, fix.title))
	}
	if len(fix.paras) > 0 {
		b.WriteString(pptxShape(false, fix.paras...))
	}
	if len(fix.grouped) > 0 {
		b.WriteString(`<p:grpSp>` + pptxShape(false, fix.grouped...) + `</p:grpSp>`)
	}
	if len(fix.table) > 0 {
		b.WriteString(`<a:tbl>`)
		for _, row := range fix.table {
			b.WriteString(`<a:tr>`)
			for _, cell := range row {
				fmt.Fprintf(&b, `<a:tc><a:txBody><a:p><a:r><a:t>%s</a:t></a:r></a:p></a:txBody></a:tc>`, pptxEscape(cell))
			}
			b.WriteString(`</a:tr>`)
		}
		b.WriteString(`</a:tbl>`)
	}
	b.WriteString(`</p:spTree></p:cSld></p:sld>`)
	return b.String()
}

// writePPTX builds a minimal presentation. order lists slide file bases
// ("slide2") in presentation order; slides maps base to content. Notes are
// written for slides with notes fixtures.
func writePPTX(t *testing.T, name string, order []string, slides map[string]pptxSlideFixture) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(entry, content string) {
		w, err := zw.Create(entry)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	var sldIds, rels strings.Builder
	for i, base := range order {
		rid := fmt.Sprintf("rId%d", i+2)
		fmt.Fprintf(&sldIds, `<p:sldId id="%d" r:id="%s"/>`, 256+i, rid)
		fmt.Fprintf(&rels, `<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/%s.xml"/>`, rid, base)
		add("ppt/slides/"+base+".xml", pptxSlideXML(slides[base]))
		if fix := slides[base]; len(fix.notes) > 0 || len(fix.noteNums) > 0 {
			var nb strings.Builder
			nb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
				`<p:notes xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" ` +
				`xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">` +
				`<p:cSld><p:spTree>`)
			nb.WriteString(pptxShape(false, fix.notes...))
			for _, num := range fix.noteNums {
				nb.WriteString(`<p:sp><p:nvSpPr><p:cNvPr id="9" name="num"/><p:nvPr><p:ph type="sldNum"/></p:nvPr></p:nvSpPr><p:txBody>`)
				fmt.Fprintf(&nb, `<a:p><a:r><a:t>%s</a:t></a:r></a:p>`, pptxEscape(num))
				nb.WriteString(`</p:txBody></p:sp>`)
			}
			nb.WriteString(`</p:spTree></p:cSld></p:notes>`)
			notesBase := strings.Replace(base, "slide", "notesSlide", 1)
			add("ppt/notesSlides/"+notesBase+".xml", nb.String())
			add("ppt/slides/_rels/"+base+".xml.rels",
				`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
					`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
					`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesSlide" Target="../notesSlides/`+notesBase+`.xml"/>`+
					`</Relationships>`)
		}
	}
	add("ppt/presentation.xml",
		`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
			`<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" `+
			`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`+
			`<p:sldIdLst>`+sldIds.String()+`</p:sldIdLst></p:presentation>`)
	add("ppt/_rels/presentation.xml.rels",
		`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
			rels.String()+`</Relationships>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func executeDocumentPart(t *testing.T, path string, part int) documentResult {
	t.Helper()
	r := New(Config{ArtifactsDir: t.TempDir(), AttachedFiles: []string{filepath.Dir(path)}})
	args, err := json.Marshal(map[string]any{"path": path, "part": part})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Execute(context.Background(), model.ToolCall{Name: "read_document", Input: args})
	if err != nil {
		t.Fatalf("read_document(%q, part %d) failed: %v", path, part, err)
	}
	var out documentResult
	if err := json.Unmarshal([]byte(res.Output), &out); err != nil {
		t.Fatalf("output is not structured JSON: %q (%v)", res.Output, err)
	}
	return out
}

// Slide order follows presentation.xml, never the lexical ZIP order:
// slide10 is listed before slide2.
func TestReadDocumentPPTXFollowsPresentationOrder(t *testing.T) {
	path := writePPTX(t, "order.pptx", []string{"slide10", "slide2"}, map[string]pptxSlideFixture{
		"slide10": {title: "Roadmap", paras: []string{"Quarterly roadmap body."}},
		"slide2":  {title: "Method", paras: []string{"Approach body."}},
	})
	first := executeDocumentPart(t, path, 1)
	if first.Kind != "text" || first.Anchor != "slide 1 of 2: Roadmap" || first.Parts != 2 {
		t.Fatalf("first slide = %+v", first)
	}
	if !strings.Contains(first.Text, "Quarterly roadmap body.") {
		t.Fatalf("first slide text = %q", first.Text)
	}
	second := executeDocumentPart(t, path, 2)
	if second.Anchor != "slide 2 of 2: Method" {
		t.Fatalf("second slide = %+v", second)
	}
}

// Tables render as Markdown rows, grouped shapes are read, speaker notes are
// appended, and the slide-number placeholder never leaks into the notes.
func TestReadDocumentPPTXCapturesTablesNotesAndSkipsSlideNumbers(t *testing.T) {
	path := writePPTX(t, "rich.pptx", []string{"slide1"}, map[string]pptxSlideFixture{
		"slide1": {
			title:    "Penjualan",
			paras:    []string{"Paragraf pembuka."},
			grouped:  []string{"Grouped shape body."},
			table:    [][]string{{"Produk", "Total"}, {"Kopi", "42"}},
			notes:    []string{" remind the team about Q3"},
			noteNums: []string{"7"},
		},
	})
	out := executeDocumentPart(t, path, 1)
	if out.Kind != "text" {
		t.Fatalf("kind = %+v", out)
	}
	for _, want := range []string{
		"Paragraf pembuka.",
		"Grouped shape body.",
		"| Produk | Total |",
		"| Kopi | 42 |",
		"--- Speaker Notes ---",
		"remind the team about Q3",
	} {
		if !strings.Contains(out.Text, want) {
			t.Fatalf("slide text = %q, want %q", out.Text, want)
		}
	}
	if strings.Contains(out.Text, "\n7\n") || strings.HasSuffix(strings.TrimSpace(out.Text), "\n7") {
		t.Fatalf("slide-number placeholder leaked: %q", out.Text)
	}
}

// Slides without text are skipped; an empty deck is a typed no_text_layer.
func TestReadDocumentPPTXEmptySlidesReturnNoTextLayer(t *testing.T) {
	path := writePPTX(t, "empty.pptx", []string{"slide1"}, map[string]pptxSlideFixture{
		"slide1": {},
	})
	out := executeDocumentPart(t, path, 1)
	if out.Kind != "no_text_layer" || out.Format != "pptx" {
		t.Fatalf("empty deck = %+v", out)
	}
	if !strings.Contains(out.Message, "ppt/slides/") {
		t.Fatalf("message = %q", out.Message)
	}
}

// A zip-bomb-shaped entry is contained by the per-entry read cap.
func TestPPTXEntryCapContainsZipBomb(t *testing.T) {
	big := strings.Repeat("A", (8<<20)+1024)
	path := writePPTX(t, "bomb.pptx", []string{"slide1"}, map[string]pptxSlideFixture{
		"slide1": {title: "Big", paras: []string{big}},
	})
	parts, err := extractPPTXParts(path, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 {
		t.Fatalf("parts = %d, want 1", len(parts))
	}
	if got := len([]rune(parts[0].Text)); got > pptxMaxEntryBytes+1024 {
		t.Fatalf("slide text = %d runes, want within the entry cap", got)
	}
}

// Markdown headings track section anchors through the shared chunker.
func TestReadDocumentMarkdownTracksHeadingsAndChunks(t *testing.T) {
	body := "# Intro\n\nBaris pembuka.\n\n## Goals\n\nBaris tujuan satu.\nBaris tujuan dua.\n"
	path := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out := executeDocumentPart(t, path, 1)
	if out.Kind != "text" || out.Format != "md" {
		t.Fatalf("markdown = %+v", out)
	}
	if out.Anchor != "Intro" || len(out.Anchors) == 0 {
		t.Fatalf("anchors = %+v", out)
	}
	if !strings.Contains(out.Text, "# Intro") || !strings.Contains(out.Text, "Baris tujuan dua.") {
		t.Fatalf("text = %q", out.Text)
	}
}

// Binary content with a text extension is refused instead of indexed.
func TestExtractTextPartsRejectsBinary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evil.txt")
	if err := os.WriteFile(path, []byte("hello\x00world"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := extractTextParts(path, 2048); err == nil {
		t.Fatal("binary text file was accepted")
	}
}

// The v1 per-file cap keeps a single document inside the 8 GB memory budget.
func TestExtractTextPartsRejectsOversizedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "huge.txt")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(projectDocMaxFileBytes + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	file.Close()
	if _, err := extractTextParts(path, 2048); err == nil {
		t.Fatal("oversized text file was accepted")
	}
}
