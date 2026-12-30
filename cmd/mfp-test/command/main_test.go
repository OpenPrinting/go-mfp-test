// MFP - Multi-Function Printers and scanners toolkit
//
// Copyright (C) 2026 Mohammad Arman (officialmdarman@gmail.com)
// See LICENSE for license terms and conditions

package command

import (
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/OpenPrinting/go-mfp/proto/ipp"
)

// TestBuildReport verifies that buildReport correctly counts passed/failed
// results and populates all fields.
func TestBuildReport(t *testing.T) {
	results := []*testResult{
		{Config: testConfig{Name: "one-sided/color/application/pdf"}, Score: 0.98, Passed: true},
		{Config: testConfig{Name: "one-sided/monochrome/image/pwg-raster"}, Score: 0.91, Passed: false},
		{Config: testConfig{Name: "two-sided-long-edge/color/application/pdf"}, Score: 0.97, Passed: true},
	}

	r := buildReport(results)

	if r.Total != 3 {
		t.Errorf("Total: want 3, got %d", r.Total)
	}
	if r.Passed != 2 {
		t.Errorf("Passed: want 2, got %d", r.Passed)
	}
	if r.Failed != 1 {
		t.Errorf("Failed: want 1, got %d", r.Failed)
	}
	if len(r.Results) != 3 {
		t.Errorf("Results length: want 3, got %d", len(r.Results))
	}
	if r.Results[1].Name != "one-sided/monochrome/image/pwg-raster" {
		t.Errorf("Results[1].Name: got %q", r.Results[1].Name)
	}
}

// TestWriteReport verifies that writeReport produces valid JSON that
// round-trips back to the same Report.
func TestWriteReport(t *testing.T) {
	results := []*testResult{
		{Config: testConfig{Name: "one-sided/color/application/pdf"}, Score: 0.98, Passed: true},
	}
	report := buildReport(results)

	f, err := os.CreateTemp("", "mfp-test-report-*.json")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)

	if err := writeReport(path, report); err != nil {
		t.Fatalf("writeReport: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}

	var got Report
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if got.Total != 1 || got.Passed != 1 || got.Failed != 0 {
		t.Errorf("round-trip mismatch: %+v", got)
	}
}

// TestMimeToExt verifies the MIME → file extension mapping for known types.
func TestMimeToExt(t *testing.T) {
	cases := []struct {
		mime string
		want string
	}{
		{"application/pdf", ".pdf"},
		{"application/postscript", ".ps"},
		{"image/pwg-raster", ".pwg"},
		{"image/urf", ".urf"},
		{"image/jpeg", ".jpg"},
		{"image/png", ".png"},
		{"unknown/type", ".bin"},
	}

	for _, c := range cases {
		if got := mimeToExt(c.mime); got != c.want {
			t.Errorf("mimeToExt(%q) = %q, want %q", c.mime, got, c.want)
		}
	}
}

// TestConfigName verifies that configName produces the expected
// slash-separated string.
func TestConfigName(t *testing.T) {
	got := configName(ipp.KwSidesOneSided, "color", "application/pdf")
	want := "one-sided/color/application/pdf"
	if got != want {
		t.Errorf("configName = %q, want %q", got, want)
	}
}

// TestGenerateTestPNG verifies that generateTestPNG creates a non-empty
// PNG file that can be removed afterwards.
func TestGenerateTestPNG(t *testing.T) {
	path, err := generateTestPNG()
	if err != nil {
		t.Fatalf("generateTestPNG: %v", err)
	}
	defer os.Remove(path)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size() == 0 {
		t.Error("generated PNG is empty")
	}
}

// Identical crops must not hide a shift on the sheet.
func TestFilterPlacement(t *testing.T) {
	sheet := image.Rect(0, 0, 120, 100)
	center := image.Rect(40, 30, 80, 70)
	pngData := func(box image.Rectangle) []byte {
		t.Helper()
		img := image.NewGray(sheet)
		draw.Draw(img, sheet, image.White, image.Point{}, draw.Src)
		draw.Draw(img, box, image.Black, image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	ref := filepath.Join(t.TempDir(), "ref.png")
	cmd := exec.Command("./filter", "1", "user", "job", "1", "", ref)
	var original []byte
	for _, tc := range []struct {
		box     image.Rectangle
		want    contentOffset
		outside bool
	}{
		{center, contentOffset{}, false},
		{center.Add(image.Pt(1, -1)), contentOffset{1, -1}, false},
		{center.Add(image.Pt(0, -2)), contentOffset{0, -2}, false},
		{center.Add(image.Pt(-4, 4)), contentOffset{-4, 4}, false},
		{center.Add(image.Pt(0, -5)), contentOffset{0, -5}, true},
		{center.Add(image.Pt(30, 0)), contentOffset{30, 0}, true},
	} {
		data, offset, err := cropAndMeasurePNG(pngData(tc.box))
		if err != nil {
			t.Fatal(err)
		}
		if original == nil {
			original = data
		}
		if !bytes.Equal(data, original) {
			t.Errorf("different crop for %v", tc.box)
		}
		if offset != tc.want || offset.outsideTolerance("application/pdf") != tc.outside {
			t.Errorf("box %v: offset %v, outside tolerance %t", tc.box, offset, offset.outsideTolerance("application/pdf"))
		}
	}

	if (contentOffset{-2.5, -0.5}).outsideTolerance("application/pdf") {
		t.Error("rejected sub-point rounding from imagetopdf")
	}
	if (contentOffset{35.5, 96}).outsideTolerance("application/postscript") {
		t.Error("assumed a sheet size for PostScript")
	}
	if !(contentOffset{0, -2}).outsideTolerance("image/pwg-raster") {
		t.Error("used PDF render resolution for raster output")
	}

	for _, tc := range []struct {
		box  image.Rectangle
		env  []string
		want bool
	}{
		{center, nil, true},
		{image.Rect(41, 30, 80, 70), nil, false}, // one extra white column
		{image.Rectangle{}, nil, false},
		{center, []string{"PPD=/test.ppd"}, false},
	} {
		if err := os.WriteFile(ref, pngData(tc.box), 0600); err != nil {
			t.Fatal(err)
		}
		cmd.Env = tc.env
		if got, err := expectsCenteredImage(cmd, ref); err != nil || got != tc.want {
			t.Errorf("box %v env %v: expected centering %t, got %t (%v)", tc.box, tc.env, tc.want, got, err)
		}
	}
}
