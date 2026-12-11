package render

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"

	"github.com/CLBRITTON2/storytime/internal/browser"
)

// PrintPDFAndShootPNG prints the page as one PDF page 1100 px wide and as tall as the page, since a row of shots
// cannot split across pages and a paged PDF leaves large gaps, and saves the whole page at that width as a PNG, the
// image an agent opens to check the page. Both are taken under print media, where every story is open, so the PNG
// shows what the PDF holds and the height is measured with every story open. chromedp finds Chrome, or Edge when no
// Chrome is installed.
func PrintPDFAndShootPNG(htmlPath string, pdfPath string, pngPath string) error {
	absolutePath, err := filepath.Abs(htmlPath)
	if err != nil {
		return err
	}
	fileURL := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(absolutePath)}
	allocatorContext, cancelAllocator := browser.NewAllocator(nil)
	defer cancelAllocator()
	browserContext, cancelBrowser := chromedp.NewContext(allocatorContext)
	defer cancelBrowser()
	const widthPixels = 1100
	const pixelsPerInch = 96.0
	if err := chromedp.Do(browserContext, chromedp.EmulateViewport(widthPixels, 800), chromedp.Navigate(fileURL.String())); err != nil {
		return fmt.Errorf("open %s in a headless browser: %w", fileURL.String(), err)
	}
	if err := chromedp.Do(browserContext, emulatePrintMedia()); err != nil {
		return fmt.Errorf("emulate print media for %s: %w", fileURL.String(), err)
	}
	heightPixels, err := chromedp.Run(browserContext,
		chromedp.Evaluate[float64](`Math.ceil(document.documentElement.getBoundingClientRect().height)`))
	if err != nil {
		return fmt.Errorf("measure the height of %s: %w", fileURL.String(), err)
	}
	printed, err := chromedp.Run(browserContext, chromedp.PrintToPDF(
		chromedp.PDFPaper(chromedp.PaperSize{Width: widthPixels / pixelsPerInch, Height: heightPixels / pixelsPerInch}),
		chromedp.PDFMargin(0),
		chromedp.PDFPrintBackground(),
	))
	if err != nil {
		return fmt.Errorf("print %s to PDF: %w", fileURL.String(), err)
	}
	if err := os.WriteFile(pdfPath, printed, 0o644); err != nil {
		return err
	}
	shot, err := chromedp.Run(browserContext, chromedp.FullScreenshot(100))
	if err != nil {
		return fmt.Errorf("take a screenshot of %s: %w", fileURL.String(), err)
	}
	return os.WriteFile(pngPath, shot, 0o644)
}

func emulatePrintMedia() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Media: "print"})
		return err
	})
}
