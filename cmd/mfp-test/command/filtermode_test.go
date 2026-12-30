// MFP - Multi-Function Printers and scanners toolkit
//
// Copyright (C) 2026 Mohammad Arman (officialmdarman@gmail.com)
// See LICENSE for license terms and conditions
//
// Unit tests for filter-direct test mode helpers

package command

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMimeFromExt(t *testing.T) {
	cases := []struct {
		ext  string
		want string
	}{
		{".png", "image/png"},
		{".PNG", "image/png"},
		{".jpg", "image/jpeg"},
		{".jpeg", "image/jpeg"},
		{".pdf", "application/pdf"},
		{".ps", "application/postscript"},
		{".txt", "text/plain"},
		{".TXT", "text/plain"},
		{".tiff", "image/tiff"},
		{".tif", "image/tiff"},
		{".bin", "application/octet-stream"},
	}
	for _, tc := range cases {
		if got := mimeFromExt(tc.ext); got != tc.want {
			t.Errorf("mimeFromExt(%q) = %q, want %q", tc.ext, got, tc.want)
		}
	}
}

func TestOutputFormatForFilter(t *testing.T) {
	cases := []struct {
		filter  string
		want    string
		wantErr bool
	}{
		{"/usr/lib/cups/filter/imagetopdf", "application/pdf", false},
		{"/usr/lib/cups/filter/texttopdf", "application/pdf", false},
		{"/usr/lib/cups/filter/pdftopdf", "application/pdf", false},
		{"/usr/lib/cups/filter/gstoraster", "image/pwg-raster", false},
		{"/usr/lib/cups/filter/pdftops", "application/postscript", false},
		{"/usr/lib/cups/filter/rastertoescpx", "", true},
		{"/usr/lib/cups/filter/rastertopclx", "", true},
	}
	for _, tc := range cases {
		got, err := outputFormatForFilter(tc.filter)
		if (err != nil) != tc.wantErr {
			t.Errorf("outputFormatForFilter(%q) err = %v, wantErr %v", tc.filter, err, tc.wantErr)
			continue
		}
		if got != tc.want {
			t.Errorf("outputFormatForFilter(%q) = %q, want %q", tc.filter, got, tc.want)
		}
	}
}

func TestBuildFilterEnv(t *testing.T) {
	tmp := t.TempDir()
	ppd := filepath.Join(tmp, "test.ppd")
	if err := os.WriteFile(ppd, []byte("*PPD-Adobe: \"4.3\"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	env, err := buildFilterEnv([]string{"PATH=/usr/bin"}, "application/pdf", ppd)
	if err != nil {
		t.Fatalf("buildFilterEnv unexpected error: %v", err)
	}

	hasContent := false
	hasPPD := false
	for _, kv := range env {
		if kv == "CONTENT_TYPE=application/pdf" {
			hasContent = true
		}
		if strings.HasPrefix(kv, "PPD=") && strings.HasSuffix(kv, "test.ppd") {
			hasPPD = true
		}
	}
	if !hasContent {
		t.Errorf("missing CONTENT_TYPE=application/pdf in env: %v", env)
	}
	if !hasPPD {
		t.Errorf("missing PPD= in env: %v", env)
	}

	if _, err := buildFilterEnv(nil, "image/png", filepath.Join(tmp, "missing.ppd")); err == nil {
		t.Errorf("expected error for missing PPD file, got nil")
	}
}
