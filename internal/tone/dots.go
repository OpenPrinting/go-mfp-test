// MFP - Multi-Function Printers and scanners toolkit
// internal/tone - Tone test for halftoned output
//
// See LICENSE for license terms and conditions
//
// Model of printed dots

package tone

import "fmt"

// Limits of the dot size, in pixels. Bigger dots would reach pixels that
// are not adjacent.
const (
	MinDot = 0.5
	MaxDot = 2.9
)

// bitmap is the 1-bit image, true is black.
type bitmap struct {
	wid, hei int
	pix      []bool
}

// dots tells how much of the pixel is covered by ink, depending on this
// pixel and its 8 neighbors. The bit number 3*(dy+1)+(dx+1) of the index is
// the neighbor at (dx, dy).
type dots [512]float64

// newDots computes the table for round dots of the given diameter, in pixels.
func newDots(diameter float64) (*dots, error) {
	if !(diameter >= MinDot && diameter <= MaxDot) {
		return nil, fmt.Errorf("dot size must be from %g to %g pixels", MinDot, MaxDot)
	}

	const n = 32 // The pixel is sampled at n*n points
	r2 := diameter * diameter / 4
	count := [512]int{}
	for i := 0; i < n*n; i++ {
		x, y := (float64(i%n)+0.5)/n-0.5, (float64(i/n)+0.5)/n-0.5
		reach := 0 // Neighbors whose dots cover this point
		for bit := 0; bit < 9; bit++ {
			dx, dy := x-float64(bit%3-1), y-float64(bit/3-1)
			if dx*dx+dy*dy <= r2 {
				reach |= 1 << bit
			}
		}
		for index := range count {
			if index&reach != 0 {
				count[index]++
			}
		}
	}

	d := new(dots)
	for index := range d {
		d[index] = float64(count[index]) / (n * n)
	}
	return d, nil
}

// coverage returns the part of the area covered by ink, 0...1. The area
// must be at least one pixel away from edges of the bitmap.
func (d *dots) coverage(b *bitmap, x0, y0, x1, y1 int) float64 {
	sum := 0.0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			index := 0
			for bit := 0; bit < 9; bit++ {
				if b.pix[(y+bit/3-1)*b.wid+x+bit%3-1] {
					index |= 1 << bit
				}
			}
			sum += d[index]
		}
	}
	return sum / float64((x1-x0)*(y1-y0))
}
