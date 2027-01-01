// MFP - Multi-Function Printers and scanners toolkit
//
// Copyright (C) 2026 and up by Yogesh Singla (yogeshsingla481@gmail.com)
// See LICENSE for license terms and conditions
//
// Tests for the LPD test mode

package command

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// TestLPDRequiresPPD tests that --lpd cannot be used without --ppd
func TestLPDRequiresPPD(t *testing.T) {
	tests := []struct {
		argv []string
		ok   bool
	}{
		{[]string{"--lpd", "--ppd", "test.ppd"}, true},
		{[]string{"--ppd", "test.ppd", "--lpd"}, true},
		{[]string{"--lpd"}, false},
		{[]string{"--lpd", "--ppd", "test.ppd", "-m", "model.py"}, false},
		{[]string{"--ppd", "test.ppd", "-m", "model.py"}, false},
	}

	for _, test := range tests {
		_, err := Command.Parse(test.argv)
		if (err == nil) != test.ok {
			t.Errorf("%q: unexpected result: %v", test.argv, err)
		}
	}
}

// TestPPDIsMono tests ppdIsMono function
func TestPPDIsMono(t *testing.T) {
	compress := func(s string) string {
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		w.Write([]byte(s))
		w.Close()
		return buf.String()
	}

	const header = "*PPD-Adobe: \"4.3\"\n"

	tests := []struct {
		data string
		mono bool
		ok   bool
	}{
		{header + "*ColorDevice: False\n", true, true},
		{header + "*ColorDevice:\tFalse\r\n", true, true},
		{header + "*ColorDevice: True\n", false, true},
		{header + "*% *ColorDevice: True\n", true, true},
		{header, true, true},
		{compress(header + "*ColorDevice: False\n"), true, true},
		{"\x1f\x8b", false, false},
	}

	for _, test := range tests {
		file := filepath.Join(t.TempDir(), "test.ppd")
		if err := os.WriteFile(file, []byte(test.data), 0644); err != nil {
			t.Fatal(err)
		}

		mono, err := ppdIsMono(file)
		if (err == nil) != test.ok || mono != test.mono {
			t.Errorf("%q: unexpected result: %v, %v",
				test.data, mono, err)
		}
	}

	if _, err := ppdIsMono(filepath.Join(t.TempDir(), "missed")); err == nil {
		t.Errorf("missed file: error expected but didn't occur")
	}
}
