// MFP - Multi-Function Printers and scanners toolkit
//
// See LICENSE for license terms and conditions
//
// ESC/P2 command parser

// Package escp2 reads ESC/P2, the language of Epson inkjet printers.
package escp2

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// The ESC/P2 stream is a sequence of commands. All numbers are
// little-endian. There are the following kinds of commands:
//
//   CR, LF, FF, NUL    Single bytes. NULs are padding.
//   ESC x ...          Few bytes of arguments, their count depends on x.
//   ESC ( x size ...   Arguments are prefixed with their 16-bit size.
//   ESC i, ESC .       Band of pixels, see Band.
//   ESC 01 ...         Text in the EJL language, up to the next ESC.
//
// ESC ( R enters the remote mode, used for the printer settings. There,
// each command is two letters, 16-bit size and arguments. ESC NUL NUL NUL
// returns back to the normal mode.

// maxBandSize is the maximum size of unpacked [Band.Data], in bytes.
// It is well above of what printers use, and only limits memory usage
// if the input is corrupted.
const maxBandSize = 64 * 1024 * 1024

// maxEJLSize is the maximum size of the EJL text, in bytes.
const maxEJLSize = 4096

// Command is the single ESC/P2 command.
type Command struct {
	// Offset is the command position in the stream, in bytes.
	Offset int64

	// Name is the command name: "CR", "ESC @", "ESC ( v" and so on.
	// Non-printable characters are written as "NUL" and "01". Remote
	// mode commands are prefixed with "remote", e.g., "remote SN".
	Name string

	// Args contains command arguments, without the size prefix.
	// For the band of pixels it is nil, see Band instead.
	Args []byte

	// Band is not nil only for "ESC i" and "ESC .".
	Band *Band
}

// String returns the text representation of the command, for logging.
func (cmd Command) String() string {
	s := fmt.Sprintf("%#08x  %s", cmd.Offset, cmd.Name)
	switch {
	case cmd.Band != nil:
		s += "  " + cmd.Band.String()
	case cmd.Name == "ESC 01":
		s += fmt.Sprintf("  %q", cmd.Args)
	case len(cmd.Args) != 0:
		s += fmt.Sprintf("  % x", cmd.Args)
	}
	return s
}

// Band is the band of pixels, printed in the single pass of the print
// head. Its rows are not adjacent on paper: the distance between them is
// the distance between nozzles. Gaps are filled by the subsequent passes.
type Band struct {
	// Color is the ink color. "ESC ." doesn't have it and uses the
	// color set by the preceding "ESC r" or "ESC ( r". HasColor is
	// false in this case.
	Color    byte
	HasColor bool

	// BitsPerPixel is 1 or 2. With 2 bits, value is the dot size.
	BitsPerPixel int

	// XStep and YStep are distances between pixels and rows, in 1/3600
	// inch. Only "ESC ." has them. For "ESC i" they are set by the
	// preceding "ESC ( D", and here they are 0.
	XStep, YStep int

	BytesPerRow int    // Row size, in bytes
	Rows        int    // Count of rows
	Data        []byte // Unpacked pixels, BytesPerRow * Rows bytes
}

// String returns the text representation of the Band, for logging.
func (band *Band) String() string {
	s := fmt.Sprintf("bpp=%d bytes=%d rows=%d",
		band.BitsPerPixel, band.BytesPerRow, band.Rows)
	if band.HasColor {
		s = fmt.Sprintf("color=%#02x ", band.Color) + s
	}
	return s
}

// Parser splits the ESC/P2 stream into commands.
type Parser struct {
	input  *bufio.Reader // Underlying stream
	offset int64         // Current offset
	remote bool          // We are in the remote mode
	err    error         // Sticky error
}

// NewParser creates a new [Parser].
func NewParser(input io.Reader) *Parser {
	return &Parser{input: bufio.NewReader(input)}
}

// Next returns the next command.
//
// It returns [io.EOF] at the end of stream. If the stream is truncated,
// the error wraps [io.ErrUnexpectedEOF]. Unknown command is an error too:
// its size is not known, so there is no reliable way to skip it.
//
// After the first error, Next always returns the same error.
func (p *Parser) Next() (Command, error) {
	if p.err != nil {
		return Command{}, p.err
	}

	cmd := Command{Offset: p.offset}
	err := p.next(&cmd)
	if err == nil {
		return cmd, nil
	}

	if err == io.EOF && p.offset == cmd.Offset && !p.remote {
		p.err = io.EOF
		return Command{}, p.err
	}

	if errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	if cmd.Name != "" {
		err = fmt.Errorf("%s: %w", cmd.Name, err)
	}
	p.err = fmt.Errorf("offset %#x: %w", cmd.Offset, err)
	return Command{}, p.err
}

// next reads the next command into the cmd.
func (p *Parser) next(cmd *Command) error {
	c, err := p.byte()
	if err != nil {
		return err
	}

	switch {
	case c == 0x1b:
		return p.escape(cmd)
	case p.remote:
		return p.remoteCommand(cmd, c)
	}

	switch c {
	case 0x00:
		cmd.Name = "NUL"
	case '\n':
		cmd.Name = "LF"
	case '\f':
		cmd.Name = "FF"
	case '\r':
		cmd.Name = "CR"
	default:
		return fmt.Errorf("unexpected byte %#02x", c)
	}
	return nil
}

// escape reads the command that starts with ESC.
func (p *Parser) escape(cmd *Command) error {
	cmd.Name = "ESC"
	c, err := p.byte()
	if err != nil {
		return err
	}

	// In the remote mode, the only valid ESC is the one that leaves it
	if p.remote && c != 0x00 {
		return fmt.Errorf("unexpected byte %#02x in the remote mode", c)
	}

	switch c {
	case 0x00: // Leave the remote mode
		cmd.Name = "ESC NUL"
		args, err := p.bytes(2)
		if err != nil {
			return err
		}
		if args[0] != 0 || args[1] != 0 {
			return fmt.Errorf("invalid arguments % x", args)
		}
		p.remote = false

	case 0x01: // EJL
		cmd.Name = "ESC 01"
		cmd.Args, err = p.ejl()

	case '@': // Reset
		cmd.Name = "ESC @"

	case 'U', 'r': // Unidirectional printing, color
		cmd.Name = "ESC " + string(rune(c))
		cmd.Args, err = p.bytes(1)

	case '$', '\\': // Horizontal position, absolute and relative
		cmd.Name = "ESC " + string(rune(c))
		cmd.Args, err = p.bytes(2)

	case '(':
		return p.extended(cmd)

	case 'i':
		cmd.Name = "ESC i"
		cmd.Band, err = p.bandI()

	case '.':
		cmd.Name = "ESC ."
		cmd.Band, err = p.bandDot()

	default:
		return fmt.Errorf("unknown command: ESC %s", printable(c))
	}

	return err
}

// extended reads the "ESC (" command.
func (p *Parser) extended(cmd *Command) error {
	cmd.Name = "ESC ("
	c, err := p.byte()
	if err != nil {
		return err
	}

	switch c {
	case 'R': // Enter the remote mode
	case 'G': // Graphics mode
	case 'U': // Units
	case 'D': // Distance between nozzles and between pixels
	case 'K': // Monochrome or color
	case 'i': // Printer weave
	case 'e': // Dot size
	case 's': // Print speed
	case 'm': // Media type
	case 'g': // Paper cutter
	case 'S': // Paper size
	case 'C': // Page height
	case 'c': // Top and bottom margins
	case 'V', 'v': // Vertical position, absolute and relative
	case '$': // Horizontal position, absolute
	case '\\', '/': // Horizontal position, relative
	case 'r': // Color
	default:
		return fmt.Errorf("unknown command: ESC ( %s", printable(c))
	}

	cmd.Name = "ESC ( " + string(rune(c))
	cmd.Args, err = p.sized()
	if err == nil && c == 'R' {
		p.remote = true
	}
	return err
}

// remoteCommand reads the remote mode command. Its first byte is
// already consumed.
//
// There are many of these commands and most of them are not documented,
// but all have the same structure, so any name is accepted.
func (p *Parser) remoteCommand(cmd *Command, c1 byte) error {
	cmd.Name = "remote"
	c2, err := p.byte()
	if err != nil {
		return err
	}
	if !isAlnum(c1) || !isAlnum(c2) {
		return fmt.Errorf("invalid command name % x", []byte{c1, c2})
	}

	cmd.Name = "remote " + string([]byte{c1, c2})
	cmd.Args, err = p.sized()
	return err
}

// ejl reads the EJL text, up to the next ESC.
func (p *Parser) ejl() ([]byte, error) {
	var text []byte
	for {
		next, err := p.input.Peek(1)
		if err != nil {
			return nil, err
		}
		if next[0] == 0x1b {
			return text, nil
		}
		if len(text) == maxEJLSize {
			return nil, errors.New("text is too long")
		}

		c, err := p.byte()
		if err != nil {
			return nil, err
		}
		text = append(text, c)
	}
}

// bandI reads parameters and data of the "ESC i" command.
func (p *Parser) bandI() (*Band, error) {
	hdr, err := p.bytes(7)
	if err != nil {
		return nil, err
	}

	band := &Band{
		Color:        hdr[0],
		HasColor:     true,
		BitsPerPixel: int(hdr[2]),
		BytesPerRow:  int(binary.LittleEndian.Uint16(hdr[3:5])),
		Rows:         int(binary.LittleEndian.Uint16(hdr[5:7])),
	}
	if band.BitsPerPixel != 1 && band.BitsPerPixel != 2 {
		return nil, fmt.Errorf("unsupported bits per pixel %d",
			band.BitsPerPixel)
	}

	return band, p.bandData(band, hdr[1])
}

// bandDot reads parameters and data of the "ESC ." command.
func (p *Parser) bandDot() (*Band, error) {
	hdr, err := p.bytes(6)
	if err != nil {
		return nil, err
	}

	band := &Band{
		BitsPerPixel: 1,
		YStep:        int(hdr[1]),
		XStep:        int(hdr[2]),
		BytesPerRow:  (int(binary.LittleEndian.Uint16(hdr[4:6])) + 7) / 8,
		Rows:         int(hdr[3]),
	}

	return band, p.bandData(band, hdr[0])
}

// bandData reads pixels of the band.
func (p *Parser) bandData(band *Band, compression byte) error {
	size := band.BytesPerRow * band.Rows
	if size == 0 || size > maxBandSize {
		return fmt.Errorf("invalid band size: %d rows of %d bytes",
			band.Rows, band.BytesPerRow)
	}

	var err error
	switch compression {
	case 0:
		band.Data, err = p.bytes(size)
	case 1:
		band.Data, err = p.unpack(size)
	default:
		err = fmt.Errorf("unsupported compression %d", compression)
	}
	return err
}

// unpack reads the run-length encoded data. The size is the size of
// the unpacked data. The packed size is not known in advance.
//
// Each run starts with the control byte c:
//
//	0...127:   c+1 literal bytes follow
//	128...255: the next byte is repeated 257-c times
func (p *Parser) unpack(size int) ([]byte, error) {
	// Don't trust the size until we see the data
	data := make([]byte, 0, min(size, 65536))

	for len(data) < size {
		c, err := p.byte()
		if err != nil {
			return nil, err
		}

		n := int(c) + 1
		if c >= 128 {
			n = 257 - int(c)
		}
		if len(data)+n > size {
			return nil, fmt.Errorf(
				"run of %d bytes at %d exceeds the band size %d",
				n, len(data), size)
		}

		if c < 128 {
			run, err := p.bytes(n)
			if err != nil {
				return nil, err
			}
			data = append(data, run...)
			continue
		}

		v, err := p.byte()
		if err != nil {
			return nil, err
		}
		for ; n > 0; n-- {
			data = append(data, v)
		}
	}

	return data, nil
}

// sized reads 16-bit size, then that many bytes.
func (p *Parser) sized() ([]byte, error) {
	size, err := p.bytes(2)
	if err != nil {
		return nil, err
	}
	return p.bytes(int(binary.LittleEndian.Uint16(size)))
}

// byte reads the single byte.
func (p *Parser) byte() (byte, error) {
	c, err := p.input.ReadByte()
	if err == nil {
		p.offset++
	}
	return c, err
}

// bytes reads exactly n bytes.
func (p *Parser) bytes(n int) ([]byte, error) {
	// Large buffers grow as data arrives, so truncated input
	// cannot cause the large allocation.
	const chunk = 65536

	data := make([]byte, 0, min(n, chunk))
	for len(data) < n {
		start := len(data)
		data = append(data, make([]byte, min(n-start, chunk))...)
		got, err := io.ReadFull(p.input, data[start:])
		p.offset += int64(got)
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	return data, nil
}

// isAlnum reports if c is the ASCII letter or digit.
func isAlnum(c byte) bool {
	return '0' <= c && c <= '9' || 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z'
}

// printable formats the command character for the error message.
func printable(c byte) string {
	if c > 0x20 && c < 0x7f {
		return string(rune(c))
	}
	return fmt.Sprintf("%#02x", c)
}
