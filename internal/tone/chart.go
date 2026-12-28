// MFP - Multi-Function Printers and scanners toolkit
// internal/tone - Tone test for halftoned output
//
// See LICENSE for license terms and conditions
//
// Test chart

package tone

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"

	"github.com/OpenPrinting/go-mfp/imgconv"
)

// The chart is a column of gray patches from black to white in the black
// frame. The frame is used to find patches on the page.
const (
	chartWid   = 600 // Chart size, in 1/100 inch
	chartHei   = 850
	chartFrame = 10 // Frame width
	patchHei   = 48
	patchCount = (chartHei - 2*chartFrame) / patchHei
)

// level returns the gray level of the patch, 0 is black.
func level(patch int) uint8 {
	return uint8((255*patch + (patchCount-1)/2) / (patchCount - 1))
}

// patchTop returns the top of the patch in the chart.
func patchTop(patch int) int {
	return chartFrame + patch*patchHei
}

// Chart returns the chart as the image. Its resolution is 100 DPI.
func Chart() image.Image {
	img := image.NewGray(image.Rect(0, 0, chartWid, chartHei))
	inner := img.Rect.Inset(chartFrame)
	draw.Draw(img, inner, image.White, image.Point{}, draw.Src)
	for i := 0; i < patchCount; i++ {
		r := image.Rect(inner.Min.X, patchTop(i), inner.Max.X, patchTop(i+1))
		draw.Draw(img, r, image.NewUniform(color.Gray{Y: level(i)}), image.Point{}, draw.Src)
	}
	return img
}

// ChartPDF returns the chart as the PDF file with the single Letter page.
//
// Patches are filled rectangles, not the image. Ghostscript (at least 10.02)
// prints DeviceGray images darker than anything else of the same color,
// including DeviceRGB images.
func ChartPDF() []byte {
	const scale = 0.72 // points per 1/100 inch
	var page bytes.Buffer
	fmt.Fprintf(&page, "%g 0 0 %g 90 90 cm\n", scale, scale)
	fmt.Fprintf(&page, "0 g 0 0 %d %d re f\n", chartWid, chartHei)
	inner := chartWid - 2*chartFrame
	fmt.Fprintf(&page, "1 g %d %d %d %d re f\n", chartFrame, chartFrame, inner, chartHei-2*chartFrame)
	for i := 0; i < patchCount; i++ {
		fmt.Fprintf(&page, "%.5f g %d %d %d %d re f\n", float64(level(i))/255,
			chartFrame, chartHei-patchTop(i+1), inner, patchHei)
	}

	objects := []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]/Resources<<>>/Contents 4 0 R>>",
		fmt.Sprintf("<</Length %d>>stream\n%s\nendstream", page.Len(), page.String()),
	}
	var out, xref bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	for i, obj := range objects {
		fmt.Fprintf(&xref, "%010d 00000 n \n", out.Len())
		fmt.Fprintf(&out, "%d 0 obj%s endobj\n", i+1, obj)
	}
	start := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n%strailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n",
		len(objects)+1, xref.String(), len(objects)+1, start)
	return out.Bytes()
}

// readBitmap reads the 1-bit page.
func readBitmap(page imgconv.Reader) (*bitmap, error) {
	wid, hei := page.Size()
	b := &bitmap{wid: wid, hei: hei, pix: make([]bool, wid*hei)}
	row := page.NewRow()
	for y := 0; y < hei; y++ {
		if _, err := page.Read(row); err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
		gray, ok := row.(imgconv.RowGray8)
		if !ok {
			return nil, errNot1Bit
		}
		for x, c := range gray {
			if c.Y != 0 && c.Y != 255 {
				return nil, errNot1Bit
			}
			b.pix[y*wid+x] = c.Y == 0
		}
	}
	return b, nil
}

// errNot1Bit is returned for the output without halftoning.
var errNot1Bit = errors.New("not a 1-bit raster")

// bounds returns the bounding box of black pixels.
func (b *bitmap) bounds() image.Rectangle {
	r := image.Rectangle{}
	for y := 0; y < b.hei; y++ {
		for x, black := range b.pix[y*b.wid : (y+1)*b.wid] {
			if black {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}
