// MFP - Multi-Function Printers and scanners toolkit
// internal/tone - Tone test for halftoned output
//
// See LICENSE for license terms and conditions
//
// Package documentation

// Package tone checks how dark the halftoned 1-bit raster will be on paper.
//
// Printed dots are bigger than pixels, so scattered pixels print much
// darker than the same number of pixels gathered into larger dots. This is
// not visible in the raster itself. The package prints the chart of gray
// patches with round dots of the given size and measures how much of the
// paper is covered.
package tone
