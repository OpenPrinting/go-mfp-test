// MFP - Multi-Function Printers and scanners toolkit
//
// Copyright (C) 2026 Mohammad Arman (officialmdarman@gmail.com)
// See LICENSE for license terms and conditions
//
// Filter-direct test mode for mfp-test

package command

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/OpenPrinting/go-mfp-test/internal/evaluate"
	"github.com/OpenPrinting/go-mfp/log"
)

// filterSearchPaths are the directories searched for a filter binary when
// only a bare name (e.g. "imagetopdf") is given instead of a full path.
var filterSearchPaths = []string{
	"/usr/lib/cups/filter",
	"/usr/local/lib/cups/filter",
	"/usr/lib/x86_64-linux-gnu/cups/filter",
}

// runFilterMode runs a cups-filter binary directly on the input image,
// bypassing the virtual printer and CUPS queue entirely.
// It is invoked when --filter is specified on the command line.
func runFilterMode(ctx context.Context, filterArg, imgPath string,
	eval *evaluate.Evaluator, threshold float64, verbose bool) error {

	filterPath, err := resolveFilter(filterArg)
	if err != nil {
		return err
	}
	log.Info(ctx, "filter-direct mode: %s", filterPath)

	// Use built-in color test image if no --image was given.
	generated := false
	if imgPath == "" {
		imgPath, err = generateTestPNG()
		if err != nil {
			return fmt.Errorf("generate test image: %w", err)
		}
		generated = true
	}
	if generated {
		defer os.Remove(imgPath)
	}

	result, err := runFilterTest(ctx, filterPath, imgPath, eval, threshold, verbose)
	if err != nil {
		return fmt.Errorf("filter test: %w", err)
	}

	if result.Passed {
		fmt.Printf("PASS  score=%.4f  filter=%s\n", result.Score, filepath.Base(filterPath))
		return nil
	}
	fmt.Printf("FAIL  score=%.4f  filter=%s\n", result.Score, filepath.Base(filterPath))
	if result.FailureReason != "" {
		return fmt.Errorf("filter test failed: %s", result.FailureReason)
	}
	return fmt.Errorf("filter test failed: score %.4f below threshold %.4f", result.Score, threshold)
}

// runFilterTest invokes filterPath as a CUPS filter on imgPath, captures
// its stdout, converts to PNG, and evaluates image similarity.
func runFilterTest(ctx context.Context, filterPath, imgPath string,
	eval *evaluate.Evaluator, threshold float64, verbose bool) (*testResult, error) {

	contentType := mimeFromExt(filepath.Ext(imgPath))
	outFormat := outputFormatForFilter(filterPath)

	// CUPS filter calling convention:
	//   filter job-id user title copies options [file]
	cmd := exec.CommandContext(ctx, filterPath,
		"1", "testuser", "mfp-filter-test", "1", "", imgPath)
	cmd.Env = append(os.Environ(),
		"CONTENT_TYPE="+contentType,
		"PRINTER=mfp-test",
		"DEVICE_URI=file:/dev/null",
	)

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("run filter %q: %w", filterPath, err)
	}
	if verbose {
		log.Info(ctx, "filter produced %d bytes (format=%s)", len(output), outFormat)
	}

	if eval == nil {
		return &testResult{Score: 1.0, Passed: true}, nil
	}

	// Convert filter output to PNG.
	pngData, err := convertToPNG(output, outFormat, filterRenderDPI)
	if err != nil {
		return nil, fmt.Errorf("convert filter output to PNG: %w", err)
	}

	pngData, offset, err := cropAndMeasurePNG(pngData)
	if err != nil {
		return nil, fmt.Errorf("crop: %w", err)
	}

	capturedPNG, err := os.CreateTemp("", "mfp-filter-*.png")
	if err != nil {
		return nil, err
	}
	defer os.Remove(capturedPNG.Name())

	if _, err := capturedPNG.Write(pngData); err != nil {
		capturedPNG.Close()
		return nil, err
	}
	capturedPNG.Close()

	res, err := eval.Compare(imgPath, capturedPNG.Name(), threshold, verbose)
	if err != nil {
		return nil, fmt.Errorf("evaluate: %w", err)
	}

	result := &testResult{Score: res.Score, Passed: res.Passed, Details: res.Details}
	if result.Passed && contentType == "image/png" && offset.outsideTolerance(outFormat) {
		centered, err := expectsCenteredImage(cmd, imgPath)
		if err != nil {
			return nil, fmt.Errorf("check reference position: %w", err)
		}
		if centered {
			result.Passed = false
			result.FailureReason = fmt.Sprintf("off-center content (dx=%+.1f, dy=%+.1f pixels)", offset.x, offset.y)
		}
	}
	return result, nil
}

// expectsCenteredImage only assumes sheet centering for default image jobs.
// CUPS options can specify placement and a PPD can have asymmetric margins.
func expectsCenteredImage(cmd *exec.Cmd, path string) (bool, error) {
	if cmd.Args[5] != "" { // CUPS filter options
		return false, nil
	}
	for _, entry := range cmd.Env {
		if ppd, ok := strings.CutPrefix(entry, "PPD="); ok && ppd != "" {
			return false, nil
		}
	}

	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return false, err
	}
	if opaque, ok := img.(interface{ Opaque() bool }); !ok || !opaque.Opaque() {
		return false, nil
	}
	box, offset := measureContent(img)
	// Even one extra white column on the source can span several pixels
	// after scaling. Apply rounding tolerance only to the rendered output.
	return !box.Empty() && offset == (contentOffset{}), nil
}

// resolveFilter returns the full path to a filter binary.
// If filterArg is already an absolute or relative path that exists, it is
// returned as-is. Otherwise the standard cups filter directories are searched.
func resolveFilter(filterArg string) (string, error) {
	if strings.Contains(filterArg, "/") {
		return filterArg, nil
	}
	for _, dir := range filterSearchPaths {
		p := filepath.Join(dir, filterArg)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("filter %q not found in %v", filterArg, filterSearchPaths)
}

// mimeFromExt returns a MIME type for a file extension.
func mimeFromExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".pdf":
		return "application/pdf"
	case ".ps":
		return "application/postscript"
	case ".tiff", ".tif":
		return "image/tiff"
	default:
		return "application/octet-stream"
	}
}

// outputFormatForFilter guesses the output MIME type from the filter name.
// Most cups-filters that convert TO pdf have "topdf" in their name;
// those that convert to raster have "toraster".
func outputFormatForFilter(filterPath string) string {
	name := strings.ToLower(filepath.Base(filterPath))
	switch {
	case strings.Contains(name, "topdf"):
		return "application/pdf"
	case strings.Contains(name, "toraster"):
		return "image/pwg-raster"
	case strings.Contains(name, "tops"):
		return "application/postscript"
	default:
		return "application/pdf"
	}
}
