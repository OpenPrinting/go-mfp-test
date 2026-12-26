// MFP - Multi-Function Printers and scanners toolkit
//
// See LICENSE for license terms and conditions
//
// Tests for the ESC/P2 command parser

package escp2

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

// testPage is the small but complete page. It has the same structure as
// pages that Gutenprint generates for the Epson L1300.
const testPage = "\x00" +
	"\x1b\x01@EJL 1284.4\n@EJL     \n" +
	"\x1b@" +
	"\x1b(R\x08\x00\x00REMOTE1" +
	"SN\x01\x00\x00" +
	"\x1b\x00\x00\x00" +
	"\x1b(G\x01\x00\x01" +
	"\x1bU\x00" +
	"\x1b(v\x04\x00\x38\x03\x00\x00" +
	"\x1b($\x04\x00\x01\x00\x00\x00" +
	"\x1bi\x40\x01\x02\x03\x00\x02\x00" + "\xfe\x55" + "\x02\x1b\x0d\x0c" +
	"\r" +
	"\x1bi\x02\x00\x01\x02\x00\x02\x00" + "\x01\x02\x03\x04" +
	"\r\n\f"

// testPageCommands are commands of the testPage.
var testPageCommands = []Command{
	{Offset: 0, Name: "NUL"},
	{Offset: 1, Name: "ESC 01", Args: []byte("@EJL 1284.4\n@EJL     \n")},
	{Offset: 25, Name: "ESC @"},
	{Offset: 27, Name: "ESC ( R", Args: []byte("\x00REMOTE1")},
	{Offset: 40, Name: "remote SN", Args: []byte{0}},
	{Offset: 45, Name: "ESC NUL"},
	{Offset: 49, Name: "ESC ( G", Args: []byte{1}},
	{Offset: 55, Name: "ESC U", Args: []byte{0}},
	{Offset: 58, Name: "ESC ( v", Args: []byte{0x38, 3, 0, 0}},
	{Offset: 67, Name: "ESC ( $", Args: []byte{1, 0, 0, 0}},
	{Offset: 76, Name: "ESC i", Band: &Band{
		Color: 0x40, HasColor: true,
		BitsPerPixel: 2, BytesPerRow: 3, Rows: 2,
		Data: []byte{0x55, 0x55, 0x55, 0x1b, 0x0d, 0x0c},
	}},
	{Offset: 91, Name: "CR"},
	{Offset: 92, Name: "ESC i", Band: &Band{
		Color: 0x02, HasColor: true,
		BitsPerPixel: 1, BytesPerRow: 2, Rows: 2,
		Data: []byte{1, 2, 3, 4},
	}},
	{Offset: 105, Name: "CR"},
	{Offset: 106, Name: "LF"},
	{Offset: 107, Name: "FF"},
}

// parseAll returns all commands until the error. At the normal end
// of stream the error is nil.
func parseAll(input string) ([]Command, error) {
	var commands []Command
	p := NewParser(strings.NewReader(input))
	for {
		cmd, err := p.Next()
		if err == io.EOF {
			return commands, nil
		}
		if err != nil {
			return commands, err
		}
		commands = append(commands, cmd)
	}
}

func TestParserPage(t *testing.T) {
	commands, err := parseAll(testPage)
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != len(testPageCommands) {
		t.Fatalf("got %d commands, want %d",
			len(commands), len(testPageCommands))
	}
	for i, want := range testPageCommands {
		if !reflect.DeepEqual(commands[i], want) {
			t.Errorf("command %d:\ngot  %v %v\nwant %v %v", i,
				commands[i], commands[i].Band, want, want.Band)
		}
	}
}

// TestParserCommands checks commands that are not used by the testPage.
func TestParserCommands(t *testing.T) {
	tests := []struct {
		input string
		want  Command
	}{
		{"\x1br\x02", Command{Name: "ESC r", Args: []byte{2}}},
		{"\x1b\\\x34\x12", Command{Name: "ESC \\", Args: []byte{0x34, 0x12}}},
		{"\x1b$\x34\x12", Command{Name: "ESC $", Args: []byte{0x34, 0x12}}},
		{"\x1b(r\x02\x00\x01\x04", Command{Name: "ESC ( r", Args: []byte{1, 4}}},
		{"\x1b(\\\x04\x00\xa0\x05\x07\x00",
			Command{Name: "ESC ( \\", Args: []byte{0xa0, 5, 7, 0}}},

		// 12 pixels per row, so 2 bytes. Not compressed.
		{"\x1b.\x00\x28\x0a\x02\x0c\x00\xff\xf0\x00\x10",
			Command{Name: "ESC .", Band: &Band{
				BitsPerPixel: 1, XStep: 10, YStep: 40,
				BytesPerRow: 2, Rows: 2,
				Data: []byte{0xff, 0xf0, 0x00, 0x10}}}},

		// The same, compressed
		{"\x1b.\x01\x28\x0a\x02\x0c\x00\xfd\xaa",
			Command{Name: "ESC .", Band: &Band{
				BitsPerPixel: 1, XStep: 10, YStep: 40,
				BytesPerRow: 2, Rows: 2,
				Data: []byte{0xaa, 0xaa, 0xaa, 0xaa}}}},
	}

	for _, tc := range tests {
		commands, err := parseAll(tc.input)
		if err != nil {
			t.Errorf("%q: %v", tc.input, err)
			continue
		}
		if len(commands) != 1 || !reflect.DeepEqual(commands[0], tc.want) {
			t.Errorf("%q: got %v, want %v", tc.input, commands, tc.want)
		}
	}
}

// TestParserRunLengths checks runs of every possible length.
func TestParserRunLengths(t *testing.T) {
	for c := 0; c < 256; c++ {
		var packed, want []byte
		if c < 128 {
			for i := 0; i <= c; i++ {
				want = append(want, byte(i))
			}
			packed = append([]byte{byte(c)}, want...)
		} else {
			want = bytes.Repeat([]byte{0xa5}, 257-c)
			packed = []byte{byte(c), 0xa5}
		}

		input := string([]byte{0x1b, 'i', 0, 1, 1, byte(len(want)), 0, 1, 0}) +
			string(packed) + "\r"
		commands, err := parseAll(input)
		if err != nil {
			t.Errorf("control byte %d: %v", c, err)
			continue
		}
		if len(commands) != 2 || !bytes.Equal(commands[0].Band.Data, want) {
			t.Errorf("control byte %d: got %v", c, commands)
		}
	}
}

func TestParserErrors(t *testing.T) {
	tests := []struct {
		input string
		err   string
	}{
		{"\r\rA", "offset 0x2: unexpected byte 0x41"},
		{"\r\x1bZ", "offset 0x1: ESC: unknown command: ESC Z"},
		{"\x1b\x07", "offset 0x0: ESC: unknown command: ESC 0x07"},
		{"\x1b(Z\x00\x00", "offset 0x0: ESC (: unknown command: ESC ( Z"},
		{"\x1b\x00\x00\x01", "offset 0x0: ESC NUL: invalid arguments 00 01"},
		{"\x1b(R\x00\x00\x1b@",
			"offset 0x5: ESC: unexpected byte 0x40 in the remote mode"},
		{"\x1b(R\x00\x00\r\r",
			"offset 0x5: remote: invalid command name 0d 0d"},
		{"\x1bi\x00\x01\x08\x01\x00\x01\x00",
			"offset 0x0: ESC i: unsupported bits per pixel 8"},
		{"\x1bi\x00\x02\x01\x01\x00\x01\x00",
			"offset 0x0: ESC i: unsupported compression 2"},
		{"\x1bi\x00\x01\x01\x00\x00\x01\x00",
			"offset 0x0: ESC i: invalid band size: 1 rows of 0 bytes"},
		{"\x1bi\x00\x01\x01\xff\xff\xff\xff",
			"offset 0x0: ESC i: invalid band size: 65535 rows of 65535 bytes"},
		{"\x1bi\x00\x01\x01\x04\x00\x01\x00\x01\x00\x00\xfe\x00",
			"offset 0x0: ESC i: run of 3 bytes at 2 exceeds the band size 4"},
		{"\x1b\x01" + strings.Repeat("x", maxEJLSize+1),
			"offset 0x0: ESC 01: text is too long"},
	}

	for _, tc := range tests {
		_, err := parseAll(tc.input)
		if err == nil {
			err = errors.New("no error")
		}
		if err.Error() != tc.err {
			t.Errorf("%.20q:\ngot  %s\nwant %s", tc.input, err, tc.err)
		}
	}
}

// TestParserTruncated cuts the testPage at every position. If the cut is
// not between commands, this must be reported.
func TestParserTruncated(t *testing.T) {
	boundary := map[int]bool{}
	for _, cmd := range testPageCommands {
		boundary[int(cmd.Offset)] = true
	}

	// The stream cannot end in the remote mode, or before the ESC that
	// ends the EJL text
	for _, cmd := range testPageCommands {
		switch cmd.Name {
		case "remote SN", "ESC NUL":
			delete(boundary, int(cmd.Offset))
		case "ESC 01":
			delete(boundary, int(cmd.Offset)+len(cmd.Args)+2)
		}
	}

	for size := 0; size < len(testPage); size++ {
		_, err := parseAll(testPage[:size])
		switch {
		case boundary[size] && err != nil:
			t.Errorf("cut at %d: unexpected error: %v", size, err)
		case !boundary[size] && !errors.Is(err, io.ErrUnexpectedEOF):
			t.Errorf("cut at %d: got %v, want io.ErrUnexpectedEOF",
				size, err)
		}
	}
}

// TestParserStickyError checks that the parser doesn't continue
// from the middle of the failed command.
func TestParserStickyError(t *testing.T) {
	p := NewParser(strings.NewReader("\x1bZ\r\r"))
	_, err1 := p.Next()
	_, err2 := p.Next()
	if err1 == nil || err1 != err2 {
		t.Errorf("got %v, then %v", err1, err2)
	}
}

func TestCommandString(t *testing.T) {
	want := map[int]string{
		1:  `0x00000001  ESC 01  "@EJL 1284.4\n@EJL     \n"`,
		2:  `0x00000019  ESC @`,
		8:  `0x0000003a  ESC ( v  38 03 00 00`,
		10: `0x0000004c  ESC i  color=0x40 bpp=2 bytes=3 rows=2`,
	}
	for i, s := range want {
		if got := testPageCommands[i].String(); got != s {
			t.Errorf("got %q, want %q", got, s)
		}
	}
}

// FuzzParser checks that the parser doesn't panic or hang, and that
// command offsets always increase.
func FuzzParser(f *testing.F) {
	f.Add([]byte(testPage))
	f.Add([]byte("\x1b.\x01\x28\x0a\x02\x0c\x00\xfd\xaa"))
	f.Fuzz(func(t *testing.T, data []byte) {
		commands, _ := parseAll(string(data))
		for i, cmd := range commands {
			if i > 0 && cmd.Offset <= commands[i-1].Offset {
				t.Fatalf("offset %d after %d",
					cmd.Offset, commands[i-1].Offset)
			}
			if b := cmd.Band; b != nil && len(b.Data) != b.BytesPerRow*b.Rows {
				t.Fatalf("%v: got %d bytes", cmd, len(b.Data))
			}
		}
	})
}
