package main

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestXLSXRows(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"xl/sharedStrings.xml":     `<sst><si><t>Pilot</t></si><si><t>Tail</t></si><si><r><t>Ba</t></r><r><t>con</t></r></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row><row><c r="A2" t="s"><v>2</v></c><c r="C2"><v>301</v></c></row></sheetData></worksheet>`,
	} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	rows, err := xlsxRows(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1][0] != "Bacon" || rows[1][1] != "" || rows[1][2] != "301" {
		t.Fatalf("rows: %q", rows)
	}
}

func TestBriefPageEscapesWhatWasTyped(t *testing.T) {
	page, err := renderBrief(briefDoc{FileName: "x", Pages: []briefPage{{Title: "<script>a</script>",
		Map: &briefMap{Threats: []briefPoint{{Label: "<b>sam</b>"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<script>", "<b>sam"} {
		if strings.Contains(string(page), bad) {
			t.Errorf("%q reached the page", bad)
		}
	}
}

func TestBriefPathStaysInTheFolder(t *testing.T) {
	p, name, err := briefPath(`..\..\evil`)
	if err != nil || strings.ContainsAny(name, `/\`) || !strings.HasPrefix(p, briefsDir()) {
		t.Fatalf("%q %q %v", p, name, err)
	}
	if _, _, err := briefPath("..."); err == nil {
		t.Error("an empty name was accepted")
	}
}
