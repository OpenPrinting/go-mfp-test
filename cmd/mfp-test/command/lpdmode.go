// MFP - Multi-Function Printers and scanners toolkit
//
// Copyright (C) 2026 and up by Yogesh Singla (yogeshsingla481@gmail.com)
// See LICENSE for license terms and conditions
//
// LPD test mode for mfp-test

package command

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"time"

	"github.com/OpenPrinting/go-mfp-test/internal/evaluate"
	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/log"
	"github.com/OpenPrinting/go-mfp/proto/lpd"
)

// lpdQueueName is the default CUPS queue name for the LPD mode.
const lpdQueueName = queueNamePrefix + "-lpd"

// lpdOptions contains parameters of the LPD mode.
type lpdOptions struct {
	PPD       string              // PPD file
	Port      int                 // LPD server port, 0 for any free port
	QueueName string              // CUPS queue name
	Image     string              // Test image file, "" for built-in
	Eval      *evaluate.Evaluator // Image evaluator, nil if not available
	Threshold float64             // Minimum similarity score to pass
	Timeout   time.Duration       // Document capture timeout
	Keep      bool                // Save captured documents
	Verbose   bool                // Verbose output
}

// runLPDMode prints the test image to the virtual LPD printer via the
// CUPS queue, created with the specified PPD file. It is invoked when
// --lpd is specified on the command line.
//
// LPD has no way to query printer capabilities, so CUPS takes them from
// the PPD file. The image is printed with the PPD default options.
func runLPDMode(ctx context.Context, opts lpdOptions) ([]*testResult, error) {
	mono, err := ppdIsMono(opts.PPD)
	if err != nil {
		return nil, err
	}

	// Start the virtual LPD printer
	ln, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", opts.Port))
	if err != nil {
		return nil, err
	}

	capture := abstract.NewDocumentCapture()
	srvr := lpd.NewServer(ctx, capture, lpd.ServerOptions{})
	go srvr.Serve(ln)
	defer srvr.Close()

	url := fmt.Sprintf("lpd://localhost:%d/%s",
		ln.Addr().(*net.TCPAddr).Port, opts.QueueName)
	log.Info(ctx, "virtual LPD printer at %s", url)

	err = CreatePPDCUPSQueue(ctx, opts.QueueName, url, opts.PPD)
	if err != nil {
		return nil, err
	}
	defer RemoveCUPSQueue(context.WithoutCancel(ctx), opts.QueueName)

	log.Info(ctx, "CUPS queue %q ready at %s", opts.QueueName, url)

	// Run the test
	cfg := testConfig{Name: "lpd", Mono: mono}
	log.Info(ctx, "running test: %s", cfg.Name)

	res, err := runTest(ctx, cfg, opts.QueueName, capture, opts.Eval,
		opts.Threshold, opts.Timeout, opts.Keep, opts.Verbose, opts.Image)

	switch {
	case err != nil:
		log.Info(ctx, "FAIL %s: %v", cfg.Name, err)
		res = &testResult{Config: cfg}
	case res.Passed:
		log.Info(ctx, "PASS %s (score=%.4f)", cfg.Name, res.Score)
	default:
		log.Info(ctx, "FAIL %s (score=%.4f < threshold=%.4f)",
			cfg.Name, res.Score, opts.Threshold)
	}

	return []*testResult{res}, nil
}

// ppdColorRegexp matches the PPD declaration of the color printer.
var ppdColorRegexp = regexp.MustCompile(`(?mi)^\*ColorDevice:[ \t]*True\b`)

// ppdIsMono reports whether the PPD file describes a monochrome printer.
// Like CUPS, it accepts gzip-compressed files and assumes the printer
// is monochrome, if the PPD file doesn't contain the ColorDevice keyword.
func ppdIsMono(file string) (bool, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return false, err
	}

	if bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
		r, err := gzip.NewReader(bytes.NewReader(data))
		if err == nil {
			data, err = io.ReadAll(r)
		}
		if err != nil {
			return false, fmt.Errorf("%s: %w", file, err)
		}
	}

	return !ppdColorRegexp.Match(data), nil
}
