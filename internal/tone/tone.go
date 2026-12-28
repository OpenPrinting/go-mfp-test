// MFP - Multi-Function Printers and scanners toolkit
// internal/tone - Tone test for halftoned output
//
// See LICENSE for license terms and conditions
//
// Measurement and comparison

package tone

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/OpenPrinting/go-mfp/imgconv"
)

// Patch is the measured patch of the chart.
type Patch struct {
	Gray    uint8   // Gray level in the chart, 0 is black
	Raster  float64 // Part of black pixels in the raster, 0...1
	Printed float64 // Part of the paper covered by ink, 0...1
}

// Measure finds the [Chart] on the page and measures its patches. The dot
// is the diameter of the printed dot, in pixels.
func Measure(page imgconv.Reader, dot float64) ([]Patch, error) {
	table, err := newDots(dot)
	if err != nil {
		return nil, err
	}
	b, err := readBitmap(page)
	if err != nil {
		return nil, err
	}

	box := b.bounds()
	ratio := float64(box.Dx()) * chartHei / (float64(box.Dy()) * chartWid)
	if box.Dx() < chartWid || !(math.Abs(ratio-1) < 0.02) {
		return nil, errors.New("test chart is not found on the page")
	}

	// Use only the middle of each patch
	pos := func(origin, size int, at, total float64) int {
		return origin + int(float64(size)*at/total)
	}
	x0 := pos(box.Min.X, box.Dx(), chartWid*0.2, chartWid)
	x1 := pos(box.Min.X, box.Dx(), chartWid*0.8, chartWid)
	patches := make([]Patch, patchCount)
	for i := range patches {
		top := float64(patchTop(i))
		y0 := pos(box.Min.Y, box.Dy(), top+patchHei*0.2, chartHei)
		y1 := pos(box.Min.Y, box.Dy(), top+patchHei*0.8, chartHei)

		black := 0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if b.pix[y*b.wid+x] {
					black++
				}
			}
		}
		patches[i] = Patch{
			Gray:    level(i),
			Raster:  float64(black) / float64((x1-x0)*(y1-y0)),
			Printed: table.coverage(b, x0, y0, x1, y1),
		}
	}
	return patches, nil
}

// Result is the comparison of the output with the reference.
type Result struct {
	Output, Reference []Patch
	Worst             int     // Patch with the biggest difference
	Diff              float64 // Its difference, positive if output is darker
}

// Compare compares the printed output with the reference.
func Compare(output, reference []Patch) Result {
	res := Result{Output: output, Reference: reference}
	for i := range output {
		diff := output[i].Printed - reference[i].Printed
		if math.Abs(diff) > math.Abs(res.Diff) {
			res.Worst, res.Diff = i, diff
		}
	}
	return res
}

// String returns the table of all patches.
func (r Result) String() string {
	var s strings.Builder
	s.WriteString("        raster, %      printed, %\n")
	s.WriteString("gray   output   ref   output   ref   diff\n")
	for i, out := range r.Output {
		ref := r.Reference[i]
		fmt.Fprintf(&s, "%4d   %6.1f %5.1f   %6.1f %5.1f  %+5.1f\n", out.Gray,
			100*out.Raster, 100*ref.Raster, 100*out.Printed, 100*ref.Printed,
			100*(out.Printed-ref.Printed))
	}
	return s.String()
}
