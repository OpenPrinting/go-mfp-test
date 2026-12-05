// MFP - Multi-Function Printers and scanners toolkit
//
// See LICENSE for license terms and conditions
//
// Tests for the URF decoder

package cupsraster

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"strings"
	"testing"
)

// makeURF builds a single-page 2x1 URF stream whose one line holds
// two literal pixels.
func makeURF(bpp, colorSpace byte, pixels []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString(urfMagic)
	binary.Write(&buf, binary.BigEndian, uint32(1)) // page count

	hdr := make([]byte, urfPageHeaderSize)
	hdr[0] = bpp
	hdr[1] = colorSpace
	binary.BigEndian.PutUint32(hdr[12:16], 2)   // width
	binary.BigEndian.PutUint32(hdr[16:20], 1)   // height
	binary.BigEndian.PutUint32(hdr[20:24], 300) // DPI
	buf.Write(hdr)

	buf.WriteByte(0)       // line repeat: 1 line
	buf.WriteByte(257 - 2) // 2 literal pixels
	buf.Write(pixels)
	return buf.Bytes()
}

// TestDecodeURFColorSpaces checks that every RGB and gray color space
// CUPS writes to URF is decoded with the right pixel values.
func TestDecodeURFColorSpaces(t *testing.T) {
	rgb := []byte{255, 0, 0, 0, 0, 255} // red, blue
	gray := []byte{0, 200}              // black, light gray

	tests := []struct {
		name    string
		bpp, cs byte
		pixels  []byte
		want0   color.Color
		want1   color.Color
	}{
		{"sRGB", 24, urfCSSRGB, rgb,
			color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}},
		{"AdobeRGB", 24, urfCSAdobeRGB, rgb,
			color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}},
		{"device RGB", 24, urfCSRGB, rgb,
			color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}},
		{"sGray", 8, urfCSSGray, gray,
			color.Gray{0}, color.Gray{200}},
		{"device gray", 8, urfCSW, gray,
			color.Gray{0}, color.Gray{200}},
	}

	for _, test := range tests {
		pages, err := DecodeURF(bytes.NewReader(makeURF(test.bpp, test.cs, test.pixels)))
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
			continue
		}
		img := pages[0]
		if got := img.At(0, 0); got != test.want0 {
			t.Errorf("%s: pixel 0: got %v, want %v", test.name, got, test.want0)
		}
		if got := img.At(1, 0); got != test.want1 {
			t.Errorf("%s: pixel 1: got %v, want %v", test.name, got, test.want1)
		}
	}
}

// TestDecodeURFUnsupported checks that color spaces the decoder cannot
// convert (CIELab, CMYK) are still rejected with a clear error.
func TestDecodeURFUnsupported(t *testing.T) {
	for _, cs := range []byte{2, 6} {
		_, err := DecodeURF(bytes.NewReader(makeURF(24, cs, make([]byte, 6))))
		if err == nil || !strings.Contains(err.Error(), "unsupported color space") {
			t.Errorf("color space %d: got %v, want unsupported color space", cs, err)
		}
	}
}
