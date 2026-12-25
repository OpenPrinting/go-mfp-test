// MFP - Multi-Function Printers and scanners toolkit
//
// See LICENSE for license terms and conditions
//
// Tests for the CUPS Raster decoder

package cupsraster

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/color"
	"io"
	"testing"
)

// cupsTestPage describes a page for makeCUPS.
type cupsTestPage struct {
	wid, hei   int
	xres, yres int
	bpc, bpp   int
	colorSpace int
	numColors  int
	data       []byte // Page data, as in the stream
}

// makeCUPS builds a CUPS Raster stream.
func makeCUPS(sync string, pages ...cupsTestPage) []byte {
	order, _, err := parseSync(sync)
	if err != nil {
		panic(err)
	}

	stream := []byte(sync)
	for _, page := range pages {
		hdr := make([]byte, pwgHeaderSize)
		put := func(off, val int) {
			order.PutUint32(hdr[off:off+4], uint32(val))
		}

		put(pwgOffWidth, page.wid)
		put(pwgOffHeight, page.hei)
		put(pwgOffHWResolutionX, page.xres)
		put(pwgOffHWResolutionY, page.yres)
		put(pwgOffBitsPerColor, page.bpc)
		put(pwgOffBitsPerPixel, page.bpp)
		put(pwgOffBytesPerLine, (page.wid*page.bpp+7)/8)
		put(pwgOffColorSpace, page.colorSpace)
		put(cupsOffNumColors, page.numColors)

		stream = append(stream, hdr...)
		stream = append(stream, page.data...)
	}
	return stream
}

// gray8 returns the 8-bit sGray test page.
func gray8(wid, hei int, data ...byte) cupsTestPage {
	return cupsTestPage{wid: wid, hei: hei, xres: 300, yres: 300,
		bpc: 8, bpp: 8, colorSpace: pwgCSSGray, numColors: 1, data: data}
}

// readCUPSPage reads all remaining rows of the page.
func readCUPSPage(page *CUPSPage) ([][]color.Color, error) {
	var rows [][]color.Color
	for {
		row := page.NewRow()
		n, err := page.Read(row)
		if err == io.EOF {
			return rows, nil
		}
		if err != nil {
			return rows, err
		}

		pixels := make([]color.Color, n)
		for x := range pixels {
			pixels[x] = row.At(x)
		}
		rows = append(rows, pixels)
	}
}

// checkCUPSRows compares decoded rows with the expected ones.
func checkCUPSRows(t *testing.T, got, want [][]color.Color) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d", len(got), len(want))
	}
	for y := range want {
		if len(got[y]) != len(want[y]) {
			t.Fatalf("row %d: got %d pixels, want %d",
				y, len(got[y]), len(want[y]))
		}
		for x := range want[y] {
			if got[y][x] != want[y][x] {
				t.Errorf("pixel %d,%d: got %v, want %v",
					x, y, got[y][x], want[y][x])
			}
		}
	}
}

// grays makes a row of gray pixels.
func grays(values ...byte) []color.Color {
	row := make([]color.Color, len(values))
	for x, v := range values {
		row[x] = color.Gray{Y: v}
	}
	return row
}

func TestParseSync(t *testing.T) {
	good := []struct {
		sync       string
		order      binary.ByteOrder
		compressed bool
	}{
		{"RaS2", binary.BigEndian, true},
		{"2SaR", binary.LittleEndian, true},
		{"RaS3", binary.BigEndian, false},
		{"3SaR", binary.LittleEndian, false},
	}
	for _, tc := range good {
		order, compressed, err := parseSync(tc.sync)
		if err != nil {
			t.Errorf("%q: unexpected error: %v", tc.sync, err)
			continue
		}
		if order != tc.order || compressed != tc.compressed {
			t.Errorf("%q: got %v, %v; want %v, %v", tc.sync,
				order, compressed, tc.order, tc.compressed)
		}
	}

	for _, sync := range []string{"", "RaS", "RaSt", "tSaR", "UNIR", "%PDF", "RaS9"} {
		if _, _, err := parseSync(sync); err == nil {
			t.Errorf("%q: expected an error", sync)
		}
	}
}

// TestCUPSPixels checks pixel values for every supported color space
// and depth, in both byte orders.
func TestCUPSPixels(t *testing.T) {
	rgb := []color.Color{
		color.RGBA{R: 1, G: 2, B: 3, A: 0xff},
		color.RGBA{R: 250, G: 128, B: 0, A: 0xff},
	}
	rgbData := []byte{1, 2, 3, 250, 128, 0}

	// 10 pixels, so the second byte is used only partially
	bits := []byte{0b10110000, 0b01111111}
	white1 := grays(255, 0, 255, 255, 0, 0, 0, 0, 0, 255)
	black1 := grays(0, 255, 0, 0, 255, 255, 255, 255, 255, 0)

	tests := []struct {
		name       string
		colorSpace int
		bpc, bpp   int
		data       []byte
		want       []color.Color
	}{
		{"W 8", cupsCSW, 8, 8, []byte{0, 100, 255}, grays(0, 100, 255)},
		{"sGray 8", pwgCSSGray, 8, 8, []byte{0, 100, 255}, grays(0, 100, 255)},
		{"K 8", pwgCSBlack, 8, 8, []byte{0, 100, 255}, grays(255, 155, 0)},
		{"W 1", cupsCSW, 1, 1, bits, white1},
		{"sGray 1", pwgCSSGray, 1, 1, bits, white1},
		{"K 1", pwgCSBlack, 1, 1, bits, black1},
		{"RGB", cupsCSRGB, 8, 24, rgbData, rgb},
		{"sRGB", pwgCSSRGB, 8, 24, rgbData, rgb},
		{"AdobeRGB", pwgCSAdobeRGB, 8, 24, rgbData, rgb},
	}

	for _, tc := range tests {
		for _, sync := range []string{"RaS3", "3SaR"} {
			t.Run(tc.name+" "+sync, func(t *testing.T) {
				stream := makeCUPS(sync, cupsTestPage{
					wid: len(tc.want), hei: 1, xres: 720, yres: 360,
					bpc: tc.bpc, bpp: tc.bpp,
					colorSpace: tc.colorSpace,
					numColors:  tc.bpp / tc.bpc,
					data:       tc.data,
				})
				if !IsCUPSRaster(stream) {
					t.Error("not detected as CUPS Raster")
				}

				r, err := NewCUPSReader(bytes.NewReader(stream))
				if err != nil {
					t.Fatal(err)
				}
				page, err := r.NextPage()
				if err != nil {
					t.Fatal(err)
				}
				if x, y := page.Resolution(); x != 720 || y != 360 {
					t.Errorf("resolution: got %dx%d, want 720x360", x, y)
				}

				got, err := readCUPSPage(page)
				if err != nil {
					t.Fatal(err)
				}
				checkCUPSRows(t, got, [][]color.Color{tc.want})
			})
		}
	}
}

// TestCUPSCompressed checks repeated lines, repeated pixels, literal
// pixels and the "blank until the end of line" code.
func TestCUPSCompressed(t *testing.T) {
	page := gray8(4, 4,
		1, 3, 7, // 2 lines of 4 pixels with value 7
		0, 253, 1, 2, 3, 4, // 1 line, 4 literal pixels
		0, 0, 9, 128, // 1 line, 1 pixel, then blank
	)

	for _, sync := range []string{"RaS2", "2SaR"} {
		r, err := NewCUPSReader(bytes.NewReader(makeCUPS(sync, page)))
		if err != nil {
			t.Fatal(err)
		}
		p, err := r.NextPage()
		if err != nil {
			t.Fatal(err)
		}
		got, err := readCUPSPage(p)
		if err != nil {
			t.Fatal(err)
		}
		checkCUPSRows(t, got, [][]color.Color{
			grays(7, 7, 7, 7),
			grays(7, 7, 7, 7),
			grays(1, 2, 3, 4),
			grays(9, 255, 255, 255),
		})
	}
}

// TestCUPSNextPage checks that NextPage skips unread rows of the
// previous page, and returns io.EOF after the last page.
func TestCUPSNextPage(t *testing.T) {
	stream := makeCUPS("3SaR",
		gray8(2, 3, 1, 2, 3, 4, 5, 6),
		gray8(1, 1, 42))

	for rows := 0; rows <= 3; rows++ {
		r, err := NewCUPSReader(bytes.NewReader(stream))
		if err != nil {
			t.Fatal(err)
		}
		page, err := r.NextPage()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < rows; i++ {
			if _, err := page.Read(page.NewRow()); err != nil {
				t.Fatal(err)
			}
		}

		page, err = r.NextPage()
		if err != nil {
			t.Fatalf("after %d rows: %v", rows, err)
		}
		got, err := readCUPSPage(page)
		if err != nil {
			t.Fatal(err)
		}
		checkCUPSRows(t, got, [][]color.Color{grays(42)})

		if _, err := r.NextPage(); err != io.EOF {
			t.Errorf("after the last page: got %v, want io.EOF", err)
		}
	}
}

// TestCUPSTruncated cuts streams at every position. Unless the cut is at
// the page boundary, this must be an error and not a normal end of data.
func TestCUPSTruncated(t *testing.T) {
	streams := map[string][]byte{
		"uncompressed": makeCUPS("3SaR", gray8(2, 2, 1, 2, 3, 4)),
		"compressed":   makeCUPS("2SaR", gray8(2, 2, 0, 255, 1, 2, 0, 1, 3)),
	}

	for name, stream := range streams {
		for size := 0; size < len(stream); size++ {
			if size == 4 {
				continue // Valid stream without pages
			}

			r, err := NewCUPSReader(bytes.NewReader(stream[:size]))
			if err == nil {
				var page *CUPSPage
				page, err = r.NextPage()
				if err == nil {
					_, err = readCUPSPage(page)
				}
			}
			if err == nil || errors.Is(err, io.EOF) {
				t.Errorf("%s: cut at %d of %d: got %v, want an error",
					name, size, len(stream), err)
			}
		}
	}
}

// TestCUPSBadHeader checks that unsupported and invalid page headers
// are rejected.
func TestCUPSBadHeader(t *testing.T) {
	tests := []struct {
		name string
		off  int
		val  uint32
	}{
		{"zero width", pwgOffWidth, 0},
		{"huge height", pwgOffHeight, 0xffffffff},
		{"zero resolution", pwgOffHWResolutionX, 0},
		{"CMYK", pwgOffColorSpace, 6},
		{"16 bits per color", pwgOffBitsPerColor, 16},
		{"wrong bits per pixel", pwgOffBitsPerPixel, 24},
		{"wrong bytes per line", pwgOffBytesPerLine, 3},
		{"wrong number of colors", cupsOffNumColors, 3},
	}

	for _, tc := range tests {
		stream := makeCUPS("3SaR", gray8(2, 1, 1, 2))
		binary.LittleEndian.PutUint32(stream[4+tc.off:], tc.val)

		r, err := NewCUPSReader(bytes.NewReader(stream))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.NextPage(); err == nil || err == io.EOF {
			t.Errorf("%s: got %v, want an error", tc.name, err)
		}
	}
}
