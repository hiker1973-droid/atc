package main

// The Briefing page: read a .miz, seat pilots and tail numbers, write the
// SMEAC and print it. The browser holds the brief while it is edited; this
// file reads missions and spreadsheets, keeps saved briefs and tail numbers,
// and renders the printable page. A loaded mission names every enemy unit,
// hidden ones included, so everything that carries one needs control rights.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vsfg7/atc/pkg/iff"
	"github.com/vsfg7/atc/pkg/miz"
	"github.com/vsfg7/atc/pkg/state"
)

func briefsDir() string         { return filepath.Join(rootDir, "briefs") }
func briefingTailsFile() string { return filepath.Join(rootDir, "briefing-roster.json") }

var briefingMu sync.Mutex

func serveBriefingUI(w http.ResponseWriter, _ *http.Request) {
	data, err := uiFS.ReadFile("briefing.html")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

// readTails is the saved pilot name -> tail number list.
func readTails() map[string]string {
	out := map[string]string{}
	if b, err := os.ReadFile(briefingTailsFile()); err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

func savedBriefs() []string {
	m, _ := filepath.Glob(filepath.Join(briefsDir(), "*.json"))
	type f struct {
		name string
		at   time.Time
	}
	var found []f
	for _, p := range m {
		if st, err := os.Stat(p); err == nil {
			found = append(found, f{strings.TrimSuffix(filepath.Base(p), ".json"), st.ModTime()})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].at.After(found[j].at) })
	out := []string{}
	for _, x := range found {
		out = append(out, x.name)
	}
	return out
}

// handleBriefing: GET the page's starting state.
func handleBriefing(w http.ResponseWriter, r *http.Request) {
	briefingMu.Lock()
	tails := readTails()
	briefingMu.Unlock()
	names := map[string]bool{}
	for n := range tails {
		names[n] = true
	}
	iffRosterMu.Lock()
	f, err := iff.ReadFile(iffRosterFile())
	iffRosterMu.Unlock()
	if err == nil {
		for _, e := range f.Pilots {
			if e.Pilot != "" {
				names[e.Pilot] = true
			}
		}
	}
	pilots := []string{}
	for n := range names {
		pilots = append(pilots, n)
	}
	sort.Strings(pilots)
	squadron, _ := brandingSnapshot()["name"].(string)
	out := map[string]any{"canEdit": who(r).Admin, "pilots": pilots, "tails": tails,
		"squadron": squadron, "missions": []localSource{}, "saved": []string{}}
	if who(r).Admin {
		out["missions"] = localMissions()
		out["saved"] = savedBriefs()
	}
	writeJSON(w, out)
}

// handleBriefingLoad: POST a mission (upload "mission" or listed "missionPath").
func handleBriefingLoad(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 300<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "could not read the upload: "+err.Error(), http.StatusBadRequest)
		return
	}
	p, cleanup, err := reportSource(r, "mission", "missionPath", localMissions())
	defer cleanup()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if p == "" {
		http.Error(w, "choose a mission file", http.StatusBadRequest)
		return
	}
	plan, err := miz.ReadPlan(p)
	if err != nil {
		http.Error(w, "could not read that mission: "+err.Error(), http.StatusBadRequest)
		return
	}
	// An upload is read from a temporary file: show the pilot's own file name.
	if _, h, err := r.FormFile("mission"); err == nil {
		if plan.Info.Name == strings.TrimSuffix(plan.Info.File, filepath.Ext(plan.Info.File)) {
			plan.Info.Name = strings.TrimSuffix(h.Filename, filepath.Ext(h.Filename))
		}
		plan.Info.File = h.Filename
	}
	plan.Info.Weather.SourcePath = ""
	writeJSON(w, map[string]any{"plan": plan, "recovery": briefingRecovery(plan)})
}

// briefingRecovery is the case the weather and start time suggest, or "" when
// the players' side has no ship with a deck.
func briefingRecovery(p *miz.Plan) string {
	if len(p.Ships) == 0 {
		return ""
	}
	hour, _ := strconv.Atoi(strings.SplitN(p.Info.StartTime, ":", 2)[0])
	night := p.Info.StartTime != "" && (hour < 6 || hour >= 19)
	ceil := p.Info.Weather.CeilFt
	if math.IsNaN(ceil) {
		ceil = 0
	}
	switch state.ComputeRecoveryCase(ceil, p.Info.Weather.VisNm, night) {
	case state.CaseThree:
		return "Case III"
	case state.CaseTwo:
		return "Case II"
	}
	return "Case I"
}

// handleBriefingSheet: POST an .xlsx as "sheet", get its first sheet's rows.
func handleBriefingSheet(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	f, _, err := r.FormFile("sheet")
	if err != nil {
		http.Error(w, "choose a spreadsheet (up to 5 MB)", http.StatusBadRequest)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rows, err := xlsxRows(data)
	if err != nil {
		http.Error(w, "could not read that spreadsheet: "+err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"rows": rows})
}

// xlsxRows reads the first worksheet of an .xlsx as text cells.
func xlsxRows(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("not an .xlsx file")
	}
	files := map[string]*zip.File{}
	var sheets []string
	for _, f := range zr.File {
		files[f.Name] = f
		if ok, _ := path.Match("xl/worksheets/*.xml", f.Name); ok {
			sheets = append(sheets, f.Name)
		}
	}
	if len(sheets) == 0 {
		return nil, fmt.Errorf("no worksheet in the file")
	}
	sort.Strings(sheets)
	sheet := sheets[0]
	if files["xl/worksheets/sheet1.xml"] != nil {
		sheet = "xl/worksheets/sheet1.xml"
	}
	decode := func(name string, v any) error {
		f := files[name]
		if f == nil {
			return nil
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		return xml.NewDecoder(io.LimitReader(rc, 20<<20)).Decode(v)
	}
	type rich struct {
		T string `xml:"t"`
		R []struct {
			T string `xml:"t"`
		} `xml:"r"`
	}
	str := func(s rich) string {
		out := s.T
		for _, r := range s.R {
			out += r.T
		}
		return out
	}
	var shared struct {
		SI []rich `xml:"si"`
	}
	if err := decode("xl/sharedStrings.xml", &shared); err != nil {
		return nil, err
	}
	var ws struct {
		Rows []struct {
			Cells []struct {
				Ref  string `xml:"r,attr"`
				Type string `xml:"t,attr"`
				V    string `xml:"v"`
				IS   rich   `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := decode(sheet, &ws); err != nil {
		return nil, err
	}
	rows := [][]string{}
	for _, row := range ws.Rows {
		var cells []string
		for _, c := range row.Cells {
			col := 0
			for _, ch := range c.Ref {
				if ch < 'A' || ch > 'Z' {
					break
				}
				col = col*26 + int(ch-'A') + 1
			}
			if col == 0 {
				col = len(cells) + 1
			}
			if col > 40 {
				continue
			}
			for len(cells) < col {
				cells = append(cells, "")
			}
			v := c.V
			switch c.Type {
			case "s":
				if i, err := strconv.Atoi(c.V); err == nil && i >= 0 && i < len(shared.SI) {
					v = str(shared.SI[i])
				}
			case "inlineStr":
				v = str(c.IS)
			}
			cells[col-1] = strings.TrimSpace(v)
		}
		if strings.Join(cells, "") != "" {
			rows = append(rows, cells)
		}
		if len(rows) >= 500 {
			break
		}
	}
	return rows, nil
}

// handleBriefingRoster: POST the whole name -> tail list.
func handleBriefingRoster(w http.ResponseWriter, r *http.Request) {
	tails := map[string]string{}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&tails); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	b, _ := json.MarshalIndent(tails, "", "  ")
	briefingMu.Lock()
	defer briefingMu.Unlock()
	if err := os.WriteFile(briefingTailsFile(), b, 0o644); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// briefPath is where a named brief is kept; safeName keeps it inside briefsDir.
func briefPath(name string) (string, string, error) {
	n := strings.Trim(safeName(strings.TrimSpace(name)), "._-")
	if n == "" {
		return "", "", fmt.Errorf("give the brief a name")
	}
	return filepath.Join(briefsDir(), n+".json"), n, nil
}

// handleBriefingSave: POST {name, state}. handleBriefingOpen: POST {name}.
func handleBriefingSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string          `json:"name"`
		State json.RawMessage `json:"state"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	p, name, err := briefPath(req.Name)
	if err == nil {
		err = os.MkdirAll(briefsDir(), 0o755)
	}
	if err == nil {
		err = os.WriteFile(p, req.State, 0o644)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"name": name, "saved": savedBriefs()})
}

func handleBriefingOpen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
	p, _, err := briefPath(req.Name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	b, err := os.ReadFile(p)
	if err != nil {
		http.Error(w, "that brief is not saved here", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

// briefDoc is a composed brief, ready to print.
type briefDoc struct {
	FileName  string      `json:"fileName"`
	Kneeboard bool        `json:"kneeboard"`
	Pages     []briefPage `json:"pages"`
}

type briefPage struct {
	Title    string         `json:"title"`
	Subtitle string         `json:"subtitle"`
	Sections []briefSection `json:"sections"`
	Map      *briefMap      `json:"map,omitempty"`
}

type briefSection struct {
	Title string     `json:"title"`
	Text  string     `json:"text"`
	Head  []string   `json:"head"`
	Rows  [][]string `json:"rows"`
}

type briefMap struct {
	Routes  []briefRoute `json:"routes"`
	Threats []briefPoint `json:"threats"`
}

type briefRoute struct {
	Label  string       `json:"label"`
	Points []briefPoint `json:"points"`
}

type briefPoint struct {
	X     float64 `json:"x"` // DCS metres north
	Y     float64 `json:"y"` // DCS metres east
	Label string  `json:"label"`
}

// routeMapSVG draws routes and shown threats north-up on a plain grid.
func routeMapSVG(m *briefMap) template.HTML {
	if m == nil {
		return ""
	}
	var all []briefPoint
	for _, r := range m.Routes {
		all = append(all, r.Points...)
	}
	all = append(all, m.Threats...)
	if len(all) == 0 {
		return ""
	}
	minX, maxX, minY, maxY := all[0].X, all[0].X, all[0].Y, all[0].Y
	for _, p := range all {
		minX, maxX = math.Min(minX, p.X), math.Max(maxX, p.X)
		minY, maxY = math.Min(minY, p.Y), math.Max(maxY, p.Y)
	}
	const w, h, pad = 700.0, 460.0, 45.0
	scale := math.Min((w-2*pad)/math.Max(maxY-minY, 1000), (h-2*pad)/math.Max(maxX-minX, 1000))
	pos := func(p briefPoint) (float64, float64) {
		return w/2 + (p.Y-(minY+maxY)/2)*scale, h/2 - (p.X-(minX+maxX)/2)*scale
	}
	esc := template.HTMLEscapeString
	colours := []string{"#1f4e9c", "#0a7d4f", "#8a4b00", "#6a2c91", "#00707a"}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %.0f %.0f" width="100%%" role="img" aria-label="Route map"><rect width="%.0f" height="%.0f" fill="#f4f6f8" stroke="#9aa5b1"/>`, w, h, w, h)
	for i, r := range m.Routes {
		c := colours[i%len(colours)]
		var pts []string
		for _, p := range r.Points {
			x, y := pos(p)
			pts = append(pts, fmt.Sprintf("%.1f,%.1f", x, y))
		}
		fmt.Fprintf(&b, `<polyline points="%s" fill="none" stroke="%s" stroke-width="2"/>`, strings.Join(pts, " "), c)
		for _, p := range r.Points {
			x, y := pos(p)
			fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="3" fill="%s"/><text x="%.1f" y="%.1f" font-size="11" fill="%s">%s</text>`, x, y, c, x+5, y-4, c, esc(p.Label))
		}
		fmt.Fprintf(&b, `<text x="10" y="%d" font-size="12" fill="%s">%s</text>`, 18+15*i, c, esc(r.Label))
	}
	for _, p := range m.Threats {
		x, y := pos(p)
		fmt.Fprintf(&b, `<path d="M%.1f %.1f l7 12 h-14 z" fill="#b00020"/><text x="%.1f" y="%.1f" font-size="11" fill="#b00020">%s</text>`, x, y-7, x+9, y+4, esc(p.Label))
	}
	// A 20 nm scale bar and a north mark.
	bar := 20 * 1852 * scale
	if bar < w/2 {
		fmt.Fprintf(&b, `<path d="M10 %.0f h%.1f" stroke="#17222c" stroke-width="3"/><text x="10" y="%.0f" font-size="11">20 nm</text>`, h-12, bar, h-18)
	}
	fmt.Fprintf(&b, `<text x="%.0f" y="20" font-size="13" font-weight="700">N &#8593;</text></svg>`, w-40)
	return template.HTML(b.String())
}

var briefTemplate = template.Must(template.New("brief").Funcs(template.FuncMap{"svg": routeMapSVG}).Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>{{.Doc.FileName}}</title><style>
@page { size: {{if .Doc.Kneeboard}}8in 10.67in{{else}}letter{{end}}; margin: 0.45in; }
body { margin: 0; font: {{if .Doc.Kneeboard}}15px{{else}}12.5px{{end}}/1.45 "Segoe UI", Arial, sans-serif; color: #17222c; background: #fff; }
.page { break-after: page; } .page:last-child { break-after: auto; }
.head { display: flex; align-items: center; gap: 12px; border-bottom: 3px solid #17222c; padding-bottom: 8px; margin-bottom: 10px; }
.head img { height: 52px; } .head h1 { margin: 0; font-size: 1.5em; } .head div div { color: #4a5a6a; }
h2 { font-size: 0.95em; text-transform: uppercase; color: #4a5a6a; border-bottom: 1px solid #c5ced6; margin: 12px 0 4px; break-after: avoid; }
.text { white-space: pre-wrap; }
table { width: 100%; border-collapse: collapse; margin-top: 4px; } th, td { border: 1px solid #c5ced6; padding: 2px 6px; text-align: left; } th { background: #eef1f4; }
tr, svg { break-inside: avoid; } svg { margin-top: 8px; }
</style></head><body>
{{range .Doc.Pages}}<div class="page">
<div class="head">{{if $.Logo}}<img src="{{$.Logo}}" alt="">{{end}}<div><h1>{{.Title}}</h1><div>{{$.Squadron}}{{if .Subtitle}} &middot; {{.Subtitle}}{{end}}</div></div></div>
{{range .Sections}}<h2>{{.Title}}</h2>{{if .Text}}<div class="text">{{.Text}}</div>{{end}}{{if .Rows}}<table><tr>{{range .Head}}<th>{{.}}</th>{{end}}</tr>{{range .Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}</table>{{end}}
{{end}}{{svg .Map}}</div>
{{end}}</body></html>`))

func renderBrief(doc briefDoc) ([]byte, error) {
	squadron, _ := brandingSnapshot()["name"].(string)
	var buf bytes.Buffer
	err := briefTemplate.Execute(&buf, map[string]any{"Doc": doc, "Squadron": squadron, "Logo": squadronLogoDataURI()})
	return buf.Bytes(), err
}

// handleBriefingRender: POST a briefDoc; the page back, or its PDF with ?pdf=1.
func handleBriefingRender(w http.ResponseWriter, r *http.Request) {
	var doc briefDoc
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&doc); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	page, err := renderBrief(doc)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if r.URL.Query().Get("pdf") != "1" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
		return
	}
	pdf, err := printPDF(r.Context(), page)
	if err != nil {
		http.Error(w, "could not make the PDF: "+err.Error(), http.StatusInternalServerError)
		return
	}
	name := safeName(doc.FileName)
	if name == "" {
		name = "brief"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, name))
	w.Write(pdf)
}
