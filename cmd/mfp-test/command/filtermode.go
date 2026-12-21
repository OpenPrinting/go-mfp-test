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
	"/usr/lib/aarch64-linux-gnu/cups/filter",
}

// runFilterMode runs a cups-filter binary directly on the input file,
// bypassing the virtual printer and CUPS queue entirely.
// It is invoked when --filter is specified on the command line.
func runFilterMode(ctx context.Context, filterArg, imgPath, options, ppdPath, refPath string,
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

	result, err := runFilterTest(ctx, filterPath, imgPath, options, ppdPath, refPath,
		eval, threshold, verbose)
	if err != nil {
		return fmt.Errorf("filter test: %w", err)
	}

	if result.Passed {
		fmt.Printf("PASS  score=%.4f  filter=%s\n", result.Score, filepath.Base(filterPath))
		return nil
	}
	fmt.Printf("FAIL  score=%.4f  filter=%s\n", result.Score, filepath.Base(filterPath))
	return fmt.Errorf("filter test failed: score %.4f below threshold %.4f", result.Score, threshold)
}

// buildFilterEnv builds the environment slice for invoking a CUPS filter.
func buildFilterEnv(base []string, contentType, ppdPath string) ([]string, error) {
	env := make([]string, 0, len(base)+4)
	env = append(env, base...)
	env = append(env,
		"CONTENT_TYPE="+contentType,
		"PRINTER=mfp-test",
		"DEVICE_URI=file:/dev/null",
	)
	if ppdPath != "" {
		absPPD, err := filepath.Abs(ppdPath)
		if err != nil {
			return nil, fmt.Errorf("resolve PPD path %q: %w", ppdPath, err)
		}
		if _, err := os.Stat(absPPD); err != nil {
			return nil, fmt.Errorf("PPD file %q: %w", absPPD, err)
		}
		env = append(env, "PPD="+absPPD)
	}
	return env, nil
}

// runFilterTest invokes filterPath as a CUPS filter on imgPath, captures
// its stdout, converts to PNG, and evaluates image similarity.
func runFilterTest(ctx context.Context, filterPath, imgPath, options, ppdPath, refPath string,
	eval *evaluate.Evaluator, threshold float64, verbose bool) (*testResult, error) {

	contentType := mimeFromExt(filepath.Ext(imgPath))
	outFormat := outputFormatForFilter(filterPath)

	env, err := buildFilterEnv(os.Environ(), contentType, ppdPath)
	if err != nil {
		return nil, err
	}

	// CUPS filter calling convention:
	//   filter job-id user title copies options [file]
	cmd := exec.CommandContext(ctx, filterPath,
		"1", "testuser", "mfp-filter-test", "1", options, imgPath)
	cmd.Env = env

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("run filter %q: %w", filterPath, err)
	}
	if len(output) == 0 {
		return nil, fmt.Errorf("filter %q produced empty output", filterPath)
	}
	if verbose {
		log.Info(ctx, "filter produced %d bytes (format=%s)", len(output), outFormat)
	}

	// For text/plain inputs without an explicit --reference PNG, verify PDF text
	// extraction (no U+FFFD replacement characters) when pdftotext is available.
	if contentType == "text/plain" && refPath == "" {
		if outFormat == "application/pdf" {
			if err := checkPDFTextExtraction(ctx, output); err != nil {
				return &testResult{Score: 0.0, Passed: false}, err
			}
		}
		return &testResult{Score: 1.0, Passed: true}, nil
	}

	if eval == nil {
		return &testResult{Score: 1.0, Passed: true}, nil
	}

	// Determine reference image path for eval.Compare.
	evalRefPath := refPath
	if evalRefPath == "" {
		if contentType == "application/pdf" || contentType == "application/postscript" {
			inData, err := os.ReadFile(imgPath)
			if err != nil {
				return nil, fmt.Errorf("read input %q: %w", imgPath, err)
			}
			refPNG, err := convertToPNG(inData, contentType, 300)
			if err != nil {
				return nil, fmt.Errorf("convert input to PNG: %w", err)
			}
			refPNG, err = cropCapturedPNG(refPNG)
			if err != nil {
				return nil, fmt.Errorf("crop input PNG: %w", err)
			}
			tmpRef, err := os.CreateTemp("", "mfp-filter-ref-*.png")
			if err != nil {
				return nil, err
			}
			defer os.Remove(tmpRef.Name())
			if _, err := tmpRef.Write(refPNG); err != nil {
				tmpRef.Close()
				return nil, err
			}
			tmpRef.Close()
			evalRefPath = tmpRef.Name()
		} else {
			evalRefPath = imgPath
		}
	}

	// Convert filter output to PNG.
	pngData, err := convertToPNG(output, outFormat, 300)
	if err != nil {
		return nil, fmt.Errorf("convert filter output to PNG: %w", err)
	}

	pngData, err = cropCapturedPNG(pngData)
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

	res, err := eval.Compare(evalRefPath, capturedPNG.Name(), threshold, verbose)
	if err != nil {
		return nil, fmt.Errorf("evaluate: %w", err)
	}

	return &testResult{Score: res.Score, Passed: res.Passed, Details: res.Details}, nil
}

// checkPDFTextExtraction verifies that pdftotext extracts non-empty text
// without U+FFFD replacement characters (missing glyph / .notdef regression).
func checkPDFTextExtraction(ctx context.Context, pdfBytes []byte) error {
	pdftotext, err := exec.LookPath("pdftotext")
	if err != nil {
		return nil
	}
	tmpPDF, err := os.CreateTemp("", "mfp-filter-text-*.pdf")
	if err != nil {
		return err
	}
	defer os.Remove(tmpPDF.Name())
	if _, err := tmpPDF.Write(pdfBytes); err != nil {
		tmpPDF.Close()
		return err
	}
	tmpPDF.Close()

	out, err := exec.CommandContext(ctx, pdftotext, tmpPDF.Name(), "-").Output()
	if err != nil {
		return fmt.Errorf("pdftotext failed: %w", err)
	}
	txt := string(out)
	if strings.ContainsRune(txt, '\uFFFD') {
		return fmt.Errorf("replacement character U+FFFD found in extracted PDF text")
	}
	if strings.TrimSpace(txt) == "" {
		return fmt.Errorf("no text extracted from PDF output")
	}
	return nil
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
	case ".txt":
		return "text/plain"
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
