// MFP - Multi-Function Printers and scanners toolkit
//
// Copyright (C) 2026 and up by Yogesh Singla (yogeshsingla481@gmail.com)
// See LICENSE for license terms and conditions
//
// Tests for the LPD test mode

package command

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenPrinting/go-mfp-test/internal/testutils"
	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/imgconv"
)

// TestLPDDocuments tests lpdDocuments function
func TestLPDDocuments(t *testing.T) {
	// Built-in documents must have the declared format
	docs, err := lpdDocuments("")
	if err != nil {
		t.Fatalf("built-in documents: %v", err)
	}
	for _, doc := range docs {
		if format := imgconv.MIMETypeDetect(doc.Data); format != doc.Format {
			t.Errorf("built-in document: format expected %q, present %q",
				doc.Format, format)
		}
	}

	// Test user-supplied files
	tests := []struct {
		data   []byte
		format string // "" if error expected
	}{
		{testutils.Images.PDF100x75, imgconv.MIMETypePDF},
		{[]byte("UNIRAST\x00\x00\x00\x00\x01"), imgconv.MIMETypeURF},
		{testutils.Images.PNG100x75rgb8, ""},
		{nil, ""},
	}

	for _, test := range tests {
		file := filepath.Join(t.TempDir(), "document")
		if err := os.WriteFile(file, test.data, 0644); err != nil {
			t.Fatal(err)
		}

		docs, err := lpdDocuments(file)
		switch {
		case test.format == "" && err == nil:
			t.Errorf("%.8q: error expected but didn't occur", test.data)
		case test.format != "" && err != nil:
			t.Errorf("%.8q: %v", test.data, err)
		case test.format != "" && docs[0].Format != test.format:
			t.Errorf("%.8q: format expected %q, present %q",
				test.data, test.format, docs[0].Format)
		}
	}

	if _, err := lpdDocuments(filepath.Join(t.TempDir(), "missed")); err == nil {
		t.Errorf("missed file: error expected but didn't occur")
	}
}

// TestCheckLPDDocument tests checkLPDDocument function
func TestCheckLPDDocument(t *testing.T) {
	doc := lpdDocument{imgconv.MIMETypePDF, []byte("%PDF-1.4\n")}

	tests := []struct {
		format string
		data   string
		ok     bool
	}{
		{imgconv.MIMETypePDF, "%PDF-1.4\n", true},
		{imgconv.MIMETypePDF, "%PDF-1.4", false},
		{imgconv.MIMETypeText, "%PDF-1.4\n", false},
	}

	for _, test := range tests {
		err := checkLPDDocument(doc, abstract.CapturedDocument{
			Params: abstract.PrinterRequest{Format: test.format},
			Data:   []byte(test.data),
		})
		if (err == nil) != test.ok {
			t.Errorf("%s %q: unexpected result: %v",
				test.format, test.data, err)
		}
	}
}
