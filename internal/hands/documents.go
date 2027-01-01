package hands

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/ledongthuc/pdf"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const mostText = 4 << 20 // text taken from one document

// TextOf reads the words of a document.
func TextOf(name string, b []byte) (text string, err error) {
	defer func() {
		if r := recover(); r != nil { // a broken file must not stop Cairn
			text, err = "", errors.New("the file is damaged")
		}
	}()
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case bytes.HasPrefix(b, []byte("%PDF-")):
		return pdfText(b)
	case ext == ".docx":
		return docxText(b)
	case ext == ".xlsx":
		return xlsxText(b)
	case ext == ".html" || ext == ".htm":
		p := ReadPage(b, "")
		return p.Text, nil
	}
	if bytes.HasPrefix(b, []byte{0xFF, 0xFE}) || bytes.HasPrefix(b, []byte{0xFE, 0xFF}) {
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			if b[0] == 0xFF {
				u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
			} else {
				u = append(u, uint16(b[i+1])|uint16(b[i])<<8)
			}
		}
		return string(utf16.Decode(u)), nil
	}
	if !looksLikeText(b) {
		return "", errors.New("this kind of file has no text Cairn can read")
	}
	return strings.ToValidUTF8(string(bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))), "�"), nil
}

func pdfText(b []byte) (string, error) {
	r, err := pdf.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", errors.New("the PDF cannot be opened. It may have a password")
	}
	var out strings.Builder
	for i := 1; i <= r.NumPage() && out.Len() < mostText; i++ {
		page := r.Page(i)
		if page.V.IsNull() {
			continue
		}
		text, err := page.GetPlainText(nil)
		if err != nil {
			continue
		}
		fmt.Fprintf(&out, "[page %d]\n%s\n", i, strings.TrimSpace(text))
	}
	return out.String(), nil
}

// unzip reads one part of an office file, with a limit against zip bombs.
func unzip(z *zip.Reader, name string) ([]byte, error) {
	f, err := z.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if len(b) == 64<<20 {
		return nil, errors.New("the file is too large inside")
	}
	return b, err
}

func docxText(b []byte) (string, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", errors.New("this is not a Word file")
	}
	part, err := unzip(z, "word/document.xml")
	if err != nil {
		return "", errors.New("this is not a Word file")
	}
	d := xml.NewDecoder(bytes.NewReader(part))
	var out strings.Builder
	inText := false
	for out.Len() < mostText {
		t, err := d.Token()
		if err != nil {
			break
		}
		switch x := t.(type) {
		case xml.StartElement:
			switch x.Name.Local {
			case "t":
				inText = true
			case "tab":
				out.WriteByte('\t')
			case "br":
				out.WriteByte('\n')
			}
		case xml.EndElement:
			switch x.Name.Local {
			case "t":
				inText = false
			case "p":
				out.WriteByte('\n')
			case "tc":
				out.WriteString(" | ")
			}
		case xml.CharData:
			if inText {
				out.Write(x)
			}
		}
	}
	return out.String(), nil
}

var cellRule = regexp.MustCompile(`^([A-Z]+)(\d+)$`)

func column(name string) int {
	n := 0
	for _, r := range name {
		n = n*26 + int(r-'A') + 1
	}
	return n - 1
}

func columnName(i int) string {
	out := ""
	for i++; i > 0; i = (i - 1) / 26 {
		out = string(rune('A'+(i-1)%26)) + out
	}
	return out
}

func xlsxText(b []byte) (string, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", errors.New("this is not an Excel file")
	}
	var shared struct {
		SI []struct {
			T string `xml:"t"`
			R []struct {
				T string `xml:"t"`
			} `xml:"r"`
		} `xml:"si"`
	}
	if part, err := unzip(z, "xl/sharedStrings.xml"); err == nil {
		_ = xml.Unmarshal(part, &shared)
	}
	word := func(i int) string {
		if i < 0 || i >= len(shared.SI) {
			return ""
		}
		s := shared.SI[i].T
		for _, r := range shared.SI[i].R {
			s += r.T
		}
		return s
	}
	var sheets []string
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") {
			sheets = append(sheets, f.Name)
		}
	}
	if len(sheets) == 0 {
		return "", errors.New("this is not an Excel file")
	}
	sort.Slice(sheets, func(i, j int) bool {
		return len(sheets[i]) < len(sheets[j]) || (len(sheets[i]) == len(sheets[j]) && sheets[i] < sheets[j])
	})
	var out strings.Builder
	for n, name := range sheets {
		part, err := unzip(z, name)
		if err != nil {
			continue
		}
		var sheet struct {
			Rows []struct {
				Cells []struct {
					R  string `xml:"r,attr"`
					T  string `xml:"t,attr"`
					V  string `xml:"v"`
					F  string `xml:"f"`
					IS struct {
						T string `xml:"t"`
					} `xml:"is"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		if xml.Unmarshal(part, &sheet) != nil {
			continue
		}
		fmt.Fprintf(&out, "[sheet %d]\n", n+1)
		w := csv.NewWriter(&out)
		for _, r := range sheet.Rows {
			var line []string
			for _, c := range r.Cells {
				at := len(line)
				if m := cellRule.FindStringSubmatch(c.R); m != nil && len(m[1]) <= 3 {
					at = column(m[1])
				}
				for len(line) <= at {
					line = append(line, "")
				}
				switch {
				case c.T == "s":
					i, _ := strconv.Atoi(c.V)
					line[at] = word(i)
				case c.T == "inlineStr":
					line[at] = c.IS.T
				case c.V == "" && c.F != "":
					line[at] = "=" + c.F
				default:
					line[at] = c.V
				}
			}
			_ = w.Write(line)
			if out.Len() > mostText {
				break
			}
		}
		w.Flush()
	}
	return out.String(), nil
}

// FileFrom makes the bytes of a file from text. The same text always gives the
// same bytes, so the result can be checked.
func FileFrom(name, text string) ([]byte, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".docx":
		return docxFrom(text)
	case ".xlsx":
		return xlsxFrom(text)
	case ".pdf", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".zip", ".exe", ".dll", ".msi", ".mp3", ".mp4", ".doc", ".xls", ".ppt", ".pptx":
		return nil, errors.New("Cairn cannot create this kind of file. Use .docx, .xlsx, .csv, .md, .txt, .html or .ics")
	case ".ics":
		return icsFrom(text)
	}
	return []byte(text), nil
}

type part struct{ name, body string }

func pack(parts ...part) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, p := range parts {
		w, err := z.CreateHeader(&zip.FileHeader{Name: p.name, Method: zip.Deflate, Modified: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(w, xml.Header+p.body); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil { // it writes the last part, so the bytes come after it
		return nil, err
	}
	return b.Bytes(), nil
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(strings.Map(func(r rune) rune {
		if r < 32 && r != '\t' {
			return -1
		}
		return r
	}, s)))
	return b.String()
}

var boldRule = regexp.MustCompile(`\*\*(.+?)\*\*`)

func docxFrom(text string) ([]byte, error) {
	run := func(s string, bold bool) string {
		if s == "" {
			return ""
		}
		mark := ""
		if bold {
			mark = "<w:rPr><w:b/></w:rPr>"
		}
		return "<w:r>" + mark + `<w:t xml:space="preserve">` + escape(s) + "</w:t></w:r>"
	}
	runs := func(s string) string {
		out, last := "", 0
		for _, m := range boldRule.FindAllStringSubmatchIndex(s, -1) {
			out += run(s[last:m[0]], false) + run(s[m[2]:m[3]], true)
			last = m[1]
		}
		return out + run(s[last:], false)
	}
	var body strings.Builder
	paragraph := func(style, s string) {
		p := ""
		if style != "" {
			p = `<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`
		}
		body.WriteString("<w:p>" + p + runs(s) + "</w:p>")
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		switch {
		case line == "":
		case strings.HasPrefix(line, "|"):
			body.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="5000" w:type="pct"/><w:tblBorders><w:top w:val="single" w:sz="4"/><w:left w:val="single" w:sz="4"/><w:bottom w:val="single" w:sz="4"/><w:right w:val="single" w:sz="4"/><w:insideH w:val="single" w:sz="4"/><w:insideV w:val="single" w:sz="4"/></w:tblBorders></w:tblPr>`)
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				row := strings.Trim(strings.TrimSpace(lines[i]), "|")
				if strings.Trim(row, "-:| ") == "" {
					continue
				}
				body.WriteString("<w:tr>")
				for _, cell := range strings.Split(row, "|") {
					body.WriteString("<w:tc><w:p>" + runs(strings.TrimSpace(cell)) + "</w:p></w:tc>")
				}
				body.WriteString("</w:tr>")
			}
			i--
			body.WriteString("</w:tbl><w:p/>")
		case strings.HasPrefix(line, "### "):
			paragraph("Heading3", line[4:])
		case strings.HasPrefix(line, "## "):
			paragraph("Heading2", line[3:])
		case strings.HasPrefix(line, "# "):
			paragraph("Heading1", line[2:])
		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* "):
			paragraph("ListParagraph", "• "+line[2:])
		default:
			paragraph("", line)
		}
	}
	const ns = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	style := func(id, name string, size int) string {
		return fmt.Sprintf(`<w:style w:type="paragraph" w:styleId="%s"><w:name w:val="%s"/><w:pPr><w:keepNext/><w:spacing w:before="240" w:after="80"/></w:pPr><w:rPr><w:b/><w:sz w:val="%d"/></w:rPr></w:style>`, id, name, size)
	}
	return pack(
		part{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`},
		part{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		part{"word/_rels/document.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		part{"word/styles.xml", `<w:styles ` + ns + `><w:docDefaults><w:rPrDefault><w:rPr><w:sz w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="120" w:line="276" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
			style("Heading1", "heading 1", 36) + style("Heading2", "heading 2", 28) + style("Heading3", "heading 3", 24) +
			`<w:style w:type="paragraph" w:styleId="ListParagraph"><w:name w:val="List Paragraph"/><w:pPr><w:ind w:left="360"/></w:pPr></w:style></w:styles>`},
		part{"word/document.xml", `<w:document ` + ns + `><w:body>` + body.String() + `<w:sectPr/></w:body></w:document>`})
}

var (
	numberRule  = regexp.MustCompile(`^-?(0|[1-9]\d{0,14})(\.\d+)?$`)
	formulaRule = regexp.MustCompile(`^=[A-Z0-9():+\-*/., $%]+$`) // no links, no other files, no programs
)

func xlsxFrom(text string) ([]byte, error) {
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\uFEFF")))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("the text is not valid CSV: %v", err)
	}
	var b strings.Builder
	for i, row := range rows {
		fmt.Fprintf(&b, `<row r="%d">`, i+1)
		for c, v := range row {
			at := columnName(c) + strconv.Itoa(i+1)
			switch {
			case v == "":
			case numberRule.MatchString(v):
				fmt.Fprintf(&b, `<c r="%s"><v>%s</v></c>`, at, v)
			case formulaRule.MatchString(v):
				fmt.Fprintf(&b, `<c r="%s"><f>%s</f></c>`, at, escape(v[1:]))
			default:
				fmt.Fprintf(&b, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, at, escape(v))
			}
		}
		b.WriteString("</row>")
	}
	const main = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"`
	return pack(
		part{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
		part{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		part{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
		part{"xl/workbook.xml", `<workbook ` + main + ` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets><calcPr fullCalcOnLoad="1"/></workbook>`},
		part{"xl/worksheets/sheet1.xml", `<worksheet ` + main + `><sheetData>` + b.String() + `</sheetData></worksheet>`})
}

// icsFrom checks a calendar and gives it the line endings the format needs.
func icsFrom(text string) ([]byte, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if !strings.HasPrefix(text, "BEGIN:VCALENDAR") || !strings.HasSuffix(text, "END:VCALENDAR") {
		return nil, errors.New("a calendar file starts with BEGIN:VCALENDAR and ends with END:VCALENDAR")
	}
	if strings.Count(text, "BEGIN:VEVENT") != strings.Count(text, "END:VEVENT") || strings.Count(text, "BEGIN:VEVENT") != strings.Count(text, "\nDTSTART") {
		return nil, errors.New("every event needs BEGIN:VEVENT, DTSTART and END:VEVENT")
	}
	return []byte(strings.ReplaceAll(text, "\n", "\r\n") + "\r\n"), nil
}

// Page is a web page as text.
type Page struct{ Title, Text string }

// ReadPage takes the visible words and links out of a web page.
func ReadPage(b []byte, base string) Page {
	doc, err := html.Parse(bytes.NewReader(b))
	if err != nil {
		return Page{}
	}
	var p Page
	var out strings.Builder
	attr := func(n *html.Node, name string) string {
		for _, a := range n.Attr {
			if a.Key == name {
				return a.Val
			}
		}
		return ""
	}
	has := func(n *html.Node, name string) bool {
		for _, a := range n.Attr {
			if a.Key == name {
				return true
			}
		}
		return false
	}
	line := func() {
		s := out.String()
		if s != "" && !strings.HasSuffix(s, "\n") {
			out.WriteByte('\n')
		}
	}
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, pre bool) {
		if out.Len() > mostText {
			return
		}
		switch n.Type {
		case html.TextNode:
			s := n.Data
			if !pre {
				s = strings.Join(strings.Fields(s), " ")
				if s != "" && strings.TrimLeft(n.Data, " \n\t\r") != n.Data {
					s = " " + s
				}
				if s != "" && strings.TrimRight(n.Data, " \n\t\r") != n.Data {
					s += " "
				}
			}
			out.WriteString(s)
			return
		case html.ElementNode:
			style := strings.ReplaceAll(strings.ToLower(attr(n, "style")), " ", "")
			if has(n, "hidden") || attr(n, "aria-hidden") == "true" || strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden") || strings.Contains(style, "font-size:0") {
				return // people cannot see it, so it is not part of the page
			}
			switch n.DataAtom {
			case atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Svg, atom.Iframe, atom.Head:
				if n.DataAtom == atom.Head {
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						if c.DataAtom == atom.Title && c.FirstChild != nil {
							p.Title = strings.Join(strings.Fields(c.FirstChild.Data), " ")
						}
					}
				}
				return
			case atom.H1, atom.H2, atom.H3, atom.H4:
				line()
				out.WriteString("\n" + strings.Repeat("#", int(n.Data[1]-'0')) + " ")
			case atom.Li:
				line()
				out.WriteString("- ")
			case atom.P, atom.Div, atom.Section, atom.Article, atom.Tr, atom.Br, atom.Table, atom.Ul, atom.Ol, atom.Blockquote, atom.Pre, atom.Header, atom.Footer, atom.Nav, atom.Main:
				line()
			case atom.Img:
				if alt := strings.TrimSpace(attr(n, "alt")); alt != "" {
					out.WriteString("[picture: " + alt + "] ")
				}
			}
		}
		start := out.Len()
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, pre || n.DataAtom == atom.Pre)
		}
		switch n.DataAtom {
		case atom.A:
			if link := absolute(base, attr(n, "href")); link != "" && strings.TrimSpace(out.String()[start:]) != "" {
				out.WriteString(" (" + link + ") ")
			}
		case atom.Td, atom.Th:
			out.WriteString(" | ")
		case atom.P, atom.Div, atom.H1, atom.H2, atom.H3, atom.H4, atom.Tr, atom.Li, atom.Pre:
			line()
		}
	}
	walk(doc, false)
	var clean []string
	empty := false
	for _, l := range strings.Split(out.String(), "\n") {
		l = strings.TrimRight(l, " \t")
		if strings.TrimSpace(l) == "" {
			empty = true
			continue
		}
		if empty && len(clean) > 0 {
			clean = append(clean, "")
		}
		empty = false
		clean = append(clean, l)
	}
	p.Text = strings.Join(clean, "\n")
	return p
}
