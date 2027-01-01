// MFP - Multi-Function Printers and scanners toolkit
//
// Copyright (C) 2027 Susmita Bhattacharya (sb2318@it.jgec.ac.in)
// See LICENSE for license terms and conditions

package command

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func encodeTestPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func makeWhiteNRGBA(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, white)
		}
	}
	return img
}

func fillRectNRGBA(img *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

func TestCropCapturedPNG(t *testing.T) {
	black := color.NRGBA{R: 0, G: 0, B: 0, A: 255}

	t.Run("BlankPage", func(t *testing.T) {
		in := encodeTestPNG(t, makeWhiteNRGBA(20, 15))
		out, err := cropCapturedPNG(in)
		if err != nil {
			t.Fatalf("cropCapturedPNG: %v", err)
		}
		if !bytes.Equal(out, in) {
			t.Errorf("blank page: expected original bytes unchanged (len %d), got len %d", len(in), len(out))
		}
	})

	t.Run("NormalCrop", func(t *testing.T) {
		img := makeWhiteNRGBA(20, 16)
		fillRectNRGBA(img, image.Rect(4, 3, 14, 11), black)
		in := encodeTestPNG(t, img)

		out, err := cropCapturedPNG(in)
		if err != nil {
			t.Fatalf("cropCapturedPNG: %v", err)
		}

		got, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("png.Decode: %v", err)
		}
		if got.Bounds().Dx() != 10 || got.Bounds().Dy() != 8 {
			t.Fatalf("dimensions: want 10x8, got %dx%d", got.Bounds().Dx(), got.Bounds().Dy())
		}
		for y := got.Bounds().Min.Y; y < got.Bounds().Max.Y; y++ {
			for x := got.Bounds().Min.X; x < got.Bounds().Max.X; x++ {
				r, g, b, _ := got.At(x, y).RGBA()
				if r != 0 || g != 0 || b != 0 {
					t.Fatalf("pixel (%d,%d): want black, got (%d,%d,%d)", x, y, r, g, b)
				}
			}
		}
	})

	t.Run("SinglePixel", func(t *testing.T) {
		img := makeWhiteNRGBA(10, 10)
		img.SetNRGBA(7, 2, black)
		in := encodeTestPNG(t, img)

		out, err := cropCapturedPNG(in)
		if err != nil {
			t.Fatalf("cropCapturedPNG: %v", err)
		}

		got, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("png.Decode: %v", err)
		}
		if got.Bounds().Dx() != 1 || got.Bounds().Dy() != 1 {
			t.Fatalf("dimensions: want 1x1, got %dx%d", got.Bounds().Dx(), got.Bounds().Dy())
		}
		r, g, b, _ := got.At(0, 0).RGBA()
		if r != 0 || g != 0 || b != 0 {
			t.Fatalf("pixel (0,0): want black, got (%d,%d,%d)", r, g, b)
		}
	})

	t.Run("SingleRow", func(t *testing.T) {
		img := makeWhiteNRGBA(12, 10)
		fillRectNRGBA(img, image.Rect(2, 5, 9, 6), black)
		in := encodeTestPNG(t, img)

		out, err := cropCapturedPNG(in)
		if err != nil {
			t.Fatalf("cropCapturedPNG: %v", err)
		}

		got, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("png.Decode: %v", err)
		}
		if got.Bounds().Dx() != 7 || got.Bounds().Dy() != 1 {
			t.Fatalf("dimensions: want 7x1, got %dx%d", got.Bounds().Dx(), got.Bounds().Dy())
		}
	})

	t.Run("SingleColumn", func(t *testing.T) {
		img := makeWhiteNRGBA(10, 12)
		fillRectNRGBA(img, image.Rect(4, 3, 5, 10), black)
		in := encodeTestPNG(t, img)

		out, err := cropCapturedPNG(in)
		if err != nil {
			t.Fatalf("cropCapturedPNG: %v", err)
		}

		got, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("png.Decode: %v", err)
		}
		if got.Bounds().Dx() != 1 || got.Bounds().Dy() != 7 {
			t.Fatalf("dimensions: want 1x7, got %dx%d", got.Bounds().Dx(), got.Bounds().Dy())
		}
	})

	t.Run("FullPage", func(t *testing.T) {
		img := image.NewNRGBA(image.Rect(0, 0, 11, 9))
		fillRectNRGBA(img, img.Bounds(), black)
		in := encodeTestPNG(t, img)

		out, err := cropCapturedPNG(in)
		if err != nil {
			t.Fatalf("cropCapturedPNG: %v", err)
		}

		got, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("png.Decode: %v", err)
		}
		if got.Bounds().Dx() != 11 || got.Bounds().Dy() != 9 {
			t.Fatalf("dimensions: want 11x9, got %dx%d", got.Bounds().Dx(), got.Bounds().Dy())
		}
	})

	t.Run("ThresholdBoundary", func(t *testing.T) {
		// 241 * 257 = 61937 <= 62000 (non-white); 242 * 257 = 62194 > 62000 (white).
		img := makeWhiteNRGBA(10, 10)
		above := color.NRGBA{R: 242, G: 242, B: 242, A: 255}
		below := color.NRGBA{R: 241, G: 241, B: 241, A: 255}
		img.SetNRGBA(1, 1, above)
		fillRectNRGBA(img, image.Rect(3, 4, 6, 7), below)
		in := encodeTestPNG(t, img)

		out, err := cropCapturedPNG(in)
		if err != nil {
			t.Fatalf("cropCapturedPNG: %v", err)
		}

		got, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("png.Decode: %v", err)
		}
		if got.Bounds().Dx() != 3 || got.Bounds().Dy() != 3 {
			t.Fatalf("dimensions: want 3x3, got %dx%d", got.Bounds().Dx(), got.Bounds().Dy())
		}
	})

	t.Run("InvalidPNG", func(t *testing.T) {
		if _, err := cropCapturedPNG([]byte("not a png")); err == nil {
			t.Fatal("expected decode error for invalid PNG, got nil")
		}
	})
}

func TestCropImageNonZeroOrigin(t *testing.T) {
	img := image.NewNRGBA(image.Rect(10, 20, 17, 27))
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	black := color.NRGBA{R: 0, G: 0, B: 0, A: 255}
	fillRectNRGBA(img, img.Bounds(), white)
	fillRectNRGBA(img, image.Rect(12, 22, 15, 25), black)

	cropped, ok := cropImage(img)
	if !ok {
		t.Fatal("expected non-blank crop, got blank")
	}

	want := image.Rect(12, 22, 15, 25)
	if cropped.Bounds() != want {
		t.Fatalf("bounds: want %v, got %v", want, cropped.Bounds())
	}
	for y := want.Min.Y; y < want.Max.Y; y++ {
		for x := want.Min.X; x < want.Max.X; x++ {
			r, g, b, _ := cropped.At(x, y).RGBA()
			if r != 0 || g != 0 || b != 0 {
				t.Fatalf("pixel (%d,%d): want black, got (%d,%d,%d)", x, y, r, g, b)
			}
		}
	}
}
