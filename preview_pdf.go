package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

const maxPreviewPDF = 32 << 20

// The preview runs in a separate invocation of the app so PDFium and its
// compiled WebAssembly pages are released when the preview finishes.
func renderPDFPreview(ctx context.Context, source io.Reader) (image.Image, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	exe, err := executablePath()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, "--render-preview-pdf", "-")
	cmd.Stdin = io.LimitReader(source, maxPreviewPDF+1)
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(data))
}

func writePDFPreview(path string, out io.Writer) error {
	var source io.Reader = os.Stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > maxPreviewPDF {
			return errors.New("PDF exceeds preview size limit")
		}
		source = f
	}
	data, err := io.ReadAll(io.LimitReader(source, maxPreviewPDF+1))
	if err != nil {
		return err
	}
	if len(data) > maxPreviewPDF {
		return errors.New("PDF exceeds preview size limit")
	}
	pool, err := webassembly.Init(webassembly.Config{
		MaxIdle: 1, MaxTotal: 1,
		FSConfig:      wazero.NewFSConfig(), // Supply only the document bytes to PDFium.
		RuntimeConfig: wazero.NewRuntimeConfig().WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).WithMemoryLimitPages(2048),
	})
	if err != nil {
		return err
	}
	defer pool.Close()
	pdf, err := pool.GetInstance(3 * time.Second)
	if err != nil {
		return err
	}
	defer pdf.Close()
	document, err := pdf.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return err
	}
	defer pdf.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: document.Document})
	render, err := pdf.RenderPageInPixels(&requests.RenderPageInPixels{
		Page:  requests.Page{ByIndex: &requests.PageByIndex{Document: document.Document, Index: 0}},
		Width: 1000, Height: 1300,
	})
	if err != nil {
		return err
	}
	defer render.Cleanup()
	return png.Encode(out, render.Result.Image)
}
