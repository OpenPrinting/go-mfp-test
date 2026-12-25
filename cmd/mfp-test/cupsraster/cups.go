// MFP - Multi-Function Printers and scanners toolkit
//
// See LICENSE for license terms and conditions
//
// CUPS Raster decoder

package cupsraster

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"image/color"
	"io"

	"github.com/OpenPrinting/go-mfp/imgconv"
)

// CUPS Raster is what CUPS sends to the classic printer drivers.
//
// It starts with the 4-byte synchronization word, then for each page
// there is a 1796-byte header followed by the page data. The header
// has the same layout as in PWG Raster, which is a subset of CUPS Raster.
//
// The synchronization word is a 32-bit number in the native byte order
// of the machine that wrote the stream. All numbers in the page header
// use the same byte order.

// mimeTypeCUPSRaster is the MIME type of the CUPS Raster.
const mimeTypeCUPSRaster = "application/vnd.cups-raster"

// cupsColorSpace values, supported by the decoder in addition
// to those shared with PWG Raster.
const (
	cupsCSW   = 0 // Device gray, luminance semantics: 0 = black
	cupsCSRGB = 1 // Device RGB, treated as sRGB
)

// cupsOffNumColors is the offset of the cupsNumColors field in the page
// header. PWG Raster doesn't use it.
const cupsOffNumColors = 420

// parseSync reports how to read a CUPS Raster stream, based on
// its first 4 bytes.
func parseSync(sync string) (order binary.ByteOrder, compressed bool, err error) {
	switch sync {
	case "RaS2":
		return binary.BigEndian, true, nil
	case "2SaR":
		return binary.LittleEndian, true, nil
	case "RaS3":
		return binary.BigEndian, false, nil
	case "3SaR":
		return binary.LittleEndian, false, nil
	case "RaSt", "tSaR":
		return nil, false, errors.New("CUPS Raster version 1 is not supported")
	}
	return nil, false, fmt.Errorf("not a CUPS Raster stream: sync word %q", sync)
}

// IsCUPSRaster reports whether data starts like a CUPS Raster stream.
// It returns false for PWG Raster, which must be decoded with [Decode].
func IsCUPSRaster(data []byte) bool {
	if len(data) < 4 || Detect(data) == FormatPWG {
		return false
	}
	switch string(data[:4]) {
	case "RaS2", "2SaR", "RaS3", "3SaR", "RaSt", "tSaR":
		return true
	}
	return false
}

// CUPSReader reads pages from the CUPS Raster stream.
type CUPSReader struct {
	input      *bufio.Reader    // Underlying stream
	order      binary.ByteOrder // Byte order of the page headers
	compressed bool             // Page data is compressed
	page       *CUPSPage        // Current page, nil if none
	err        error            // Sticky error
}

// NewCUPSReader creates a new [CUPSReader].
func NewCUPSReader(input io.Reader) (*CUPSReader, error) {
	br := bufio.NewReader(input)

	sync := make([]byte, 4)
	if _, err := io.ReadFull(br, sync); err != nil {
		return nil, fmt.Errorf("reading sync word: %w", noEOF(err))
	}

	order, compressed, err := parseSync(string(sync))
	if err != nil {
		return nil, err
	}

	return &CUPSReader{input: br, order: order, compressed: compressed}, nil
}

// NextPage returns the next page. Rows of the previous page that
// were not read yet are skipped, and that page must not be used anymore.
//
// It returns [io.EOF] if there are no more pages.
func (r *CUPSReader) NextPage() (*CUPSPage, error) {
	if r.err != nil {
		return nil, r.err
	}

	// Skip the rest of the previous page
	if r.page != nil {
		for r.page.err == nil {
			r.page.readRow()
		}
		if r.page.err != io.EOF {
			r.err = r.page.err
			return nil, r.err
		}
	}

	// Read the page header
	hdr := make([]byte, pwgHeaderSize)
	if _, err := io.ReadFull(r.input, hdr); err != nil {
		if err != io.EOF {
			err = fmt.Errorf("reading page header: %w", err)
		}
		r.err = err
		return nil, r.err
	}

	r.page, r.err = newCUPSPage(r, hdr)
	return r.page, r.err
}

// CUPSPage decodes a single page of the CUPS Raster stream, row by row.
// It implements the [imgconv.Decoder] interface.
type CUPSPage struct {
	reader       *CUPSReader // Underlying reader
	wid, hei     int         // Page size, in pixels
	xres, yres   int         // Resolution, in DPI
	bitsPerPixel int         // 1, 8 or 24
	blackOne     bool        // Ink semantics: max value = black
	line         []byte      // Current line, as in the stream
	repeat       int         // How many more rows line is good for
	y            int         // Count of rows already read
	row          imgconv.Row // Row decoding buffer
	err          error       // Sticky error, io.EOF at the end of page
}

// newCUPSPage parses the page header and creates a new CUPSPage.
func newCUPSPage(r *CUPSReader, hdr []byte) (*CUPSPage, error) {
	u32 := func(off int) int {
		return int(r.order.Uint32(hdr[off : off+4]))
	}

	page := &CUPSPage{
		reader:       r,
		wid:          u32(pwgOffWidth),
		hei:          u32(pwgOffHeight),
		xres:         u32(pwgOffHWResolutionX),
		yres:         u32(pwgOffHWResolutionY),
		bitsPerPixel: u32(pwgOffBitsPerPixel),
	}

	if err := checkDimensions(page.wid, page.hei); err != nil {
		return nil, err
	}
	if page.xres <= 0 || page.yres <= 0 {
		return nil, fmt.Errorf("invalid resolution %dx%d", page.xres, page.yres)
	}

	// Check the pixel format
	bitsPerColor := u32(pwgOffBitsPerColor)
	numColors := 1

	colorSpace := u32(pwgOffColorSpace)
	switch colorSpace {
	case cupsCSW, pwgCSSGray:
	case pwgCSBlack:
		page.blackOne = true
	case cupsCSRGB, pwgCSSRGB, pwgCSAdobeRGB:
		numColors = 3
	default:
		return nil, fmt.Errorf("unsupported color space %d", colorSpace)
	}

	// Zero means that the number of colors is defined by the color space.
	// Like libcups, reject the page if the header contradicts itself.
	if n := u32(cupsOffNumColors); n != 0 && n != numColors {
		return nil, fmt.Errorf("number of colors %d inconsistent with color space %d (want %d)",
			n, colorSpace, numColors)
	}

	if bitsPerColor != 8 && (bitsPerColor != 1 || numColors != 1) {
		return nil, fmt.Errorf("unsupported bits per color %d for color space %d",
			bitsPerColor, colorSpace)
	}

	// With the single color, all color orders are the same
	colorOrder := u32(pwgOffColorOrder)
	if colorOrder != 0 && numColors != 1 {
		return nil, fmt.Errorf("unsupported color order %d (only chunky is supported)",
			colorOrder)
	}

	if want := bitsPerColor * numColors; page.bitsPerPixel != want {
		return nil, fmt.Errorf("bits per pixel %d inconsistent with %d colors at %d bits (want %d)",
			page.bitsPerPixel, numColors, bitsPerColor, want)
	}

	bytesPerLine := u32(pwgOffBytesPerLine)
	if want := (page.wid*page.bitsPerPixel + 7) / 8; bytesPerLine != want {
		return nil, fmt.Errorf("bytes per line %d inconsistent with width %d at %d bpp (want %d)",
			bytesPerLine, page.wid, page.bitsPerPixel, want)
	}

	page.line = make([]byte, bytesPerLine)
	page.row = page.NewRow()

	return page, nil
}

// MIMEType returns the MIME type of the image being decoded.
func (page *CUPSPage) MIMEType() string {
	return mimeTypeCUPSRaster
}

// ColorModel returns the [color.Model] of image being decoded.
func (page *CUPSPage) ColorModel() color.Model {
	if page.bitsPerPixel == 24 {
		return color.RGBAModel
	}
	return color.GrayModel
}

// Size returns the image size.
func (page *CUPSPage) Size() (wid, hei int) {
	return page.wid, page.hei
}

// Resolution returns the page resolution, in DPI. The horizontal
// and vertical resolutions may differ.
func (page *CUPSPage) Resolution() (xres, yres int) {
	return page.xres, page.yres
}

// NewRow allocates a [imgconv.Row] of the appropriate type and width for
// use with the [CUPSPage.Read] function.
func (page *CUPSPage) NewRow() imgconv.Row {
	return imgconv.NewRow(page.ColorModel(), page.wid)
}

// Read returns the next image [imgconv.Row].
// It returns the resulting row length, in pixels, or an error.
func (page *CUPSPage) Read(row imgconv.Row) (int, error) {
	page.readRow()
	if page.err != nil {
		return 0, page.err
	}

	switch dst := page.row.(type) {
	case imgconv.RowGray8:
		page.decodeGray(dst)
	case imgconv.RowRGBA32:
		for x := range dst {
			rgb := page.line[x*3 : x*3+3]
			dst[x] = color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 0xff}
		}
	}

	return row.Copy(page.row), nil
}

// Close closes the page. The underlying [CUPSReader] remains usable.
func (page *CUPSPage) Close() {
}

// decodeGray decodes the current line of the 1- or 8-bit gray page.
func (page *CUPSPage) decodeGray(dst imgconv.RowGray8) {
	for x := range dst {
		var v byte
		if page.bitsPerPixel == 8 {
			v = page.line[x]
		} else if page.line[x/8]>>(7-x%8)&1 != 0 {
			v = 0xff
		}
		if page.blackOne {
			v = 0xff - v
		}
		dst[x].Y = v
	}
}

// readRow reads the next row into the page.line.
// At the end of page it sets page.err to the [io.EOF].
func (page *CUPSPage) readRow() {
	switch {
	case page.err != nil:
		return
	case page.y == page.hei:
		page.err = io.EOF
		return
	case page.repeat > 0:
		page.repeat--
	default:
		if err := page.readLine(); err != nil {
			page.err = fmt.Errorf("row %d: %w", page.y, noEOF(err))
			return
		}
	}
	page.y++
}

// readLine reads the next line from the stream.
func (page *CUPSPage) readLine() error {
	input := page.reader.input
	if !page.reader.compressed {
		_, err := io.ReadFull(input, page.line)
		return err
	}

	repeat, err := input.ReadByte()
	if err != nil {
		return err
	}
	page.repeat = int(repeat)

	fill := byte(0xff)
	if page.blackOne {
		fill = 0
	}
	return decodeLine(input, page.line, (page.bitsPerPixel+7)/8, fill)
}

// noEOF replaces [io.EOF] with the [io.ErrUnexpectedEOF]. It is used
// where the end of stream means that the stream is truncated.
func noEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}
