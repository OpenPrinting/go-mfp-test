// MFP - Multi-Function Printers and scanners toolkit
//
// Copyright (C) 2026 and up by Yogesh Singla (yogeshsingla481@gmail.com)
// See LICENSE for license terms and conditions
//
// LPD test mode for mfp-test

package command

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/OpenPrinting/go-mfp-test/internal/testutils"
	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/imgconv"
	"github.com/OpenPrinting/go-mfp/log"
	"github.com/OpenPrinting/go-mfp/proto/lpd"
)

// lpdQueueName is the default CUPS queue name for the LPD mode.
const lpdQueueName = queueNamePrefix + "-lpd"

// lpdDocument is the document being sent in the LPD mode.
type lpdDocument struct {
	Format string // Expected MIME type
	Data   []byte // Document content
}

// lpdOptions contains parameters of the LPD mode.
type lpdOptions struct {
	Port      int           // LPD server port, 0 for any free port
	QueueName string        // CUPS queue name
	File      string        // Document to send, "" for built-in documents
	Timeout   time.Duration // Document capture timeout
	Keep      bool          // Save captured documents
	Verbose   bool          // Verbose output
}

// runLPDMode sends documents to the virtual LPD printer via the raw
// CUPS queue. It is invoked when --lpd is specified on the command line.
//
// LPD has no way to query printer capabilities, and the raw queue has
// no filters. So documents are sent in the printer-ready format, and must
// be delivered without any change.
func runLPDMode(ctx context.Context, opts lpdOptions) ([]*testResult, error) {
	docs, err := lpdDocuments(opts.File)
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

	if err := CreateRawCUPSQueue(ctx, opts.QueueName, url); err != nil {
		return nil, err
	}
	defer RemoveCUPSQueue(context.WithoutCancel(ctx), opts.QueueName)

	log.Info(ctx, "CUPS queue %q ready at %s", opts.QueueName, url)

	var results []*testResult
	for _, doc := range docs {
		res := &testResult{Config: testConfig{
			Name:   "lpd/" + doc.Format,
			Format: doc.Format,
		}}
		results = append(results, res)

		log.Info(ctx, "running test: %s", res.Config.Name)
		if err := runLPDTest(ctx, doc, capture, opts); err != nil {
			log.Info(ctx, "FAIL %s: %v", res.Config.Name, err)
			continue
		}

		log.Info(ctx, "PASS %s", res.Config.Name)
		res.Score, res.Passed = 1.0, true
	}

	return results, nil
}

// runLPDTest sends a single document and checks how it was received.
func runLPDTest(ctx context.Context, doc lpdDocument,
	capture *abstract.DocumentCapture, opts lpdOptions) error {

	capture.Reset()

	// Feed document via stdin, so CUPS doesn't depend on its file name.
	cmd := exec.CommandContext(ctx, "lp",
		"-d", opts.QueueName, "-t", "mfp-test/lpd", "-o", "raw")
	cmd.Stdin = bytes.NewReader(doc.Data)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("lp: %w: %s", err, out)
	}

	select {
	case <-capture.OnDocument():
	case <-time.After(opts.Timeout):
		return fmt.Errorf("timeout: no document received after %s",
			opts.Timeout)
	case <-ctx.Done():
		return ctx.Err()
	}

	received := capture.Docs()[0]
	if opts.Verbose {
		log.Info(ctx, "captured %d bytes format=%q job=%q",
			len(received.Data), received.Params.Format,
			received.Params.JobName)
	}

	if opts.Keep {
		path := "lpd" + mimeToExt(received.Params.Format)
		if err := os.WriteFile(path, received.Data, 0644); err != nil {
			log.Info(ctx, "keep: failed to save %s: %v", path, err)
		} else {
			log.Info(ctx, "keep: saved captured document to %s", path)
		}
	}

	return checkLPDDocument(doc, received)
}

// checkLPDDocument compares the received document with the original.
func checkLPDDocument(doc lpdDocument,
	received abstract.CapturedDocument) error {

	if received.Params.Format != doc.Format {
		return fmt.Errorf("format mismatch: sent %q, received %q",
			doc.Format, received.Params.Format)
	}

	if !bytes.Equal(received.Data, doc.Data) {
		return fmt.Errorf("data mismatch: sent %d bytes, received %d bytes",
			len(doc.Data), len(received.Data))
	}

	return nil
}

// lpdDocuments returns documents to send: either the specified file or,
// if file is "", the built-in set.
func lpdDocuments(file string) ([]lpdDocument, error) {
	if file == "" {
		return []lpdDocument{
			{imgconv.MIMETypePostScript, testutils.Images.PS100x75},
			{imgconv.MIMETypePDF, testutils.Images.PDF100x75},
		}, nil
	}

	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}

	switch format := imgconv.MIMETypeDetect(data); format {
	case imgconv.MIMETypePostScript, imgconv.MIMETypePDF,
		imgconv.MIMETypePCLXL,
		imgconv.MIMETypePWGRaster, imgconv.MIMETypeURF:
		return []lpdDocument{{format, data}}, nil
	}

	return nil, fmt.Errorf(
		"%s: not a printer-ready document "+
			"(PostScript, PDF, PCL-XL, PWG Raster or URF expected)",
		filepath.Base(file))
}
