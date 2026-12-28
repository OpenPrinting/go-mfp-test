// MFP - Multi-Function Printers and scanners toolkit
// internal/tone - Tone test for halftoned output
//
// See LICENSE for license terms and conditions
//
// Tests for the tone test

package tone

import (
	"image"
	"image/color"
	"io"
	"math"
	"testing"

	"github.com/OpenPrinting/go-mfp/imgconv"
)

// testReader is the imgconv.Reader for the image.Gray
type testReader struct {
	*image.Gray
	y int
}

func (r *testReader) ColorModel() color.Model { return color.GrayModel }
func (r *testReader) Size() (wid, hei int)    { return r.Rect.Dx(), r.Rect.Dy() }
func (r *testReader) NewRow() imgconv.Row     { return make(imgconv.RowGray8, r.Rect.Dx()) }
func (r *testReader) Close()                  {}
func (r *testReader) Read(row imgconv.Row) (int, error) {
	if r.y == r.Rect.Dy() {
		return 0, io.EOF
	}
	out := row.(imgconv.RowGray8)
	for x := range out {
		out[x] = r.GrayAt(x, r.y)
	}
	r.y++
	return len(out), nil
}

// screen halftones the chart at 300 DPI, with margins around it. The black
// pixels of the 8x8 cell are added in the order of ranks.
func screen(rank func(x, y int) int) imgconv.Reader {
	const zoom, margin = 3, 50
	chart := Chart().(*image.Gray)
	img := image.NewGray(image.Rect(0, 0, chartWid*zoom+2*margin, chartHei*zoom+2*margin))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for y := 0; y < chartHei*zoom; y++ {
		for x := 0; x < chartWid*zoom; x++ {
			ink := 255 - int(chart.GrayAt(x/zoom, y/zoom).Y)
			if ink*64 > (2*rank(x%8, y%8)+1)*255/2 {
				img.SetGray(x+margin, y+margin, color.Gray{})
			}
		}
	}
	return &testReader{Gray: img}
}

// scattered is the Bayer matrix, clustered fills the cell line by line.
func scattered(x, y int) (rank int) {
	for bit := 0; bit < 3; bit++ {
		a, b := x>>bit&1, y>>bit&1
		rank = rank<<2 | (a^b)<<1 | b
	}
	return rank
}
func clustered(x, y int) int { return y*8 + x }

// TestDots tests the coverage by single dots
func TestDots(t *testing.T) {
	const center = 1 << 4
	tests := []struct {
		dot   float64
		index int
		want  float64
	}{
		{1, 0, 0},
		{1, center, math.Pi / 4},
		{1.42, center, 1}, // Reaches corners of the pixel
		{1, 511 &^ center, 0},
		{2, 1 << 5, 0.4566}, // Part of the neighbor that is inside of the pixel
	}
	for _, test := range tests {
		d, err := newDots(test.dot)
		if err != nil {
			t.Fatal(err)
		}
		if got := d[test.index]; math.Abs(got-test.want) > 0.01 {
			t.Errorf("dot %g, index %#x: got %.4f, want %.4f", test.dot, test.index, got, test.want)
		}
	}
	for _, dot := range []float64{0, -1, 3, math.NaN(), math.Inf(1)} {
		if _, err := newDots(dot); err == nil {
			t.Errorf("dot %g: error expected", dot)
		}
	}
}

// TestMeasure tests that scattered pixels print darker than clustered,
// while the raster has the same amount of black.
func TestMeasure(t *testing.T) {
	a, err := Measure(screen(scattered), 1.5)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Measure(screen(clustered), 1.5)
	if err != nil {
		t.Fatal(err)
	}
	for i := range a {
		want := 1 - float64(level(i))/255
		if math.Abs(a[i].Raster-want) > 0.03 || math.Abs(b[i].Raster-want) > 0.03 {
			t.Errorf("gray %d: raster %.3f, %.3f, want %.3f", a[i].Gray, a[i].Raster, b[i].Raster, want)
		}
		if i > 0 && (a[i].Printed > a[i-1].Printed || b[i].Printed > b[i-1].Printed) {
			t.Errorf("gray %d is darker than the previous patch", a[i].Gray)
		}
	}
	if res := Compare(a, b); res.Diff < 0.15 {
		t.Errorf("scattered pixels must be darker, got %+.3f\n%s", res.Diff, res)
	}
	if res := Compare(a, a); res.Diff != 0 {
		t.Errorf("same output: got %+.3f", res.Diff)
	}
}

// TestMeasureErrors tests pages that can't be measured
func TestMeasureErrors(t *testing.T) {
	white := image.NewGray(image.Rect(0, 0, 1000, 1000))
	for i := range white.Pix {
		white.Pix[i] = 255
	}
	if _, err := Measure(&testReader{Gray: white}, 1.5); err == nil {
		t.Error("blank page: error expected")
	}
	if _, err := Measure(&testReader{Gray: image.NewGray(white.Rect)}, 1.5); err == nil {
		t.Error("black page: error expected")
	}
	if _, err := Measure(&testReader{Gray: Chart().(*image.Gray)}, 1.5); err != errNot1Bit {
		t.Errorf("8-bit page: got %v, want %v", err, errNot1Bit)
	}
}
