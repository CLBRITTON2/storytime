package render

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"github.com/chromedp/chromedp"
)

// PrintPDF prints the page as one PDF page 1100 px wide and as tall as the page, since a row of shots cannot split
// across pages and a paged PDF leaves large gaps. chromedp finds Chrome, or Edge when no Chrome is installed.
func PrintPDF(htmlPath string, pdfPath string) error {
	absolutePath, err := filepath.Abs(htmlPath)
	if err != nil {
		return err
	}
	fileURL := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(absolutePath)}
	browserContext, cancelBrowser := chromedp.NewContext(context.Background())
	defer cancelBrowser()
	const widthPixels = 1100
	const pixelsPerInch = 96.0
	if err := chromedp.Do(browserContext, chromedp.EmulateViewport(widthPixels, 800), chromedp.Navigate(fileURL.String())); err != nil {
		return fmt.Errorf("open %s in a headless browser: %w", fileURL.String(), err)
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
	return os.WriteFile(pdfPath, printed, 0o644)
}
