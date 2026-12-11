package run

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/chromedp/chromedp"

	"github.com/CLBRITTON2/storytime/internal/browser"
	"github.com/CLBRITTON2/storytime/internal/story"
)

// visitPage opens the page in a headless browser, writes its screenshot to shotPath and returns its text. A page that
// does not load is shot too, as the browser's error page. The browser connects directly, never through the Windows
// proxy, which an app under test may point at a proxy that refuses the browser.
func visitPage(visit story.PageVisit, shotPath string) (string, error) {
	allocatorContext, cancelAllocator := browser.NewAllocator([]chromedp.ExecAllocatorOption{
		chromedp.WindowSize(int(visit.Width), int(visit.Height)), chromedp.Flag("no-proxy-server", true)})
	defer cancelAllocator()
	browserContext, cancelBrowser := chromedp.NewContext(allocatorContext)
	defer cancelBrowser()
	err := chromedp.Do(browserContext, chromedp.EmulateViewport(visit.Width, visit.Height), chromedp.Navigate(visit.URL))
	if err != nil && !errors.Is(err, chromedp.ErrPageLoad) {
		return "", fmt.Errorf("open %s in a headless browser: %w", visit.URL, err)
	}
	// A page that fails to load is swapped for the browser's error page in a new renderer, which the first session
	// cannot capture ("Not attached to an active page"), so attach to the tab again.
	targets, err := chromedp.Targets(browserContext)
	if err != nil {
		return "", fmt.Errorf("list the browser's tabs after opening %s: %w", visit.URL, err)
	}
	var pageContext context.Context
	for _, target := range targets {
		if target.Type == "page" {
			attached, cancelAttached := chromedp.NewContext(browserContext, chromedp.WithTargetID(target.TargetID))
			defer cancelAttached()
			pageContext = attached
			break
		}
	}
	if pageContext == nil {
		return "", fmt.Errorf("the browser has no tab after opening %s", visit.URL)
	}
	pageText, err := chromedp.Run(pageContext, chromedp.Evaluate[string](`document.body.innerText`))
	if err != nil {
		return "", fmt.Errorf("read the text of %s: %w", visit.URL, err)
	}
	screenshot, err := chromedp.Run(pageContext, chromedp.CaptureScreenshot())
	if err != nil {
		return "", fmt.Errorf("take a screenshot of %s: %w", visit.URL, err)
	}
	return pageText, os.WriteFile(shotPath, screenshot, 0o644)
}

func logSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// ReadLogLines returns every whole line written after start. It reads the file from its beginning when it is now
// shorter than start, since the app then replaced it.
func ReadLogLines(excerpt story.LogExcerpt, path string, start int64) ([]story.LogLine, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() < start {
		start = 0
	}
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	written, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	match := regexp.MustCompile(excerpt.Match)
	timeGroup := match.SubexpIndex("time")
	textGroup := match.SubexpIndex("text")
	lastNewline := strings.LastIndex(string(written), "\n")
	if lastNewline < 0 {
		return nil, nil
	}
	var lines []story.LogLine
	for _, text := range strings.Split(string(written[:lastNewline]), "\n") {
		text = strings.TrimRight(text, "\r")
		line := story.LogLine{Text: text}
		if groups := match.FindStringSubmatch(text); groups != nil {
			if timeGroup >= 0 {
				line.Time = groups[timeGroup]
			}
			if textGroup >= 0 {
				line.Text = groups[textGroup]
			}
		}
		if excerpt.OK != "" && regexp.MustCompile(excerpt.OK).MatchString(text) {
			line.Mark = story.MarkOK
		}
		if excerpt.Failed != "" && regexp.MustCompile(excerpt.Failed).MatchString(text) {
			line.Mark = story.MarkFailed
		}
		lines = append(lines, line)
	}
	return lines, nil
}
