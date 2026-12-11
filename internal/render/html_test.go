package render

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/CLBRITTON2/storytime/internal/browser"
	"github.com/CLBRITTON2/storytime/internal/story"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

func TestWriteHTML(t *testing.T) {
	t.Run("blankLineInSummaryStartsParagraph", blankLineInSummaryStartsParagraph)
	t.Run("onlyTheWindowShotKeepsItsColumn", onlyTheWindowShotKeepsItsColumn)
	t.Run("windowShotSpansTheFewestColumnsThatHoldItsWidth", windowShotSpansTheFewestColumnsThatHoldItsWidth)
	t.Run("windowShotHasNoAddedTitleBar", windowShotHasNoAddedTitleBar)
	t.Run("onlyALogCardHasTheVerboseBox", onlyALogCardHasTheVerboseBox)
	t.Run("pageLoadsNoExternalResource", pageLoadsNoExternalResource)
	t.Run("shotThatIsNoImageFailsWithItsPath", shotThatIsNoImageFailsWithItsPath)
}

func pageLoadsNoExternalResource(t *testing.T) {
	page := story.Page{Title: "A page", Summary: "Summary.", Tested: "Tested."}
	htmlPath := filepath.Join(t.TempDir(), "index.html")
	err := WriteHTML(page, story.Engineer, htmlPath)
	require.NoError(t, err)
	content, err := os.ReadFile(htmlPath)
	require.NoError(t, err)

	require.NotContains(t, string(content), "http")
}

func blankLineInSummaryStartsParagraph(t *testing.T) {
	page := story.Page{Title: "A page", Summary: "First part.\n\nSecond part.", Tested: "Tested."}
	htmlPath := filepath.Join(t.TempDir(), "index.html")
	err := WriteHTML(page, story.Engineer, htmlPath)
	require.NoError(t, err)
	content, err := os.ReadFile(htmlPath)
	require.NoError(t, err)
	shown := string(content)
	require.Contains(t, shown, "<p>First part.</p>\n      <p>Second part.</p>")
}

func writePNG(t *testing.T, path string, width int, height int) {
	t.Helper()
	shotFile, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, png.Encode(shotFile, image.NewRGBA(image.Rect(0, 0, width, height))))
	require.NoError(t, shotFile.Close())
}

func onlyTheWindowShotKeepsItsColumn(t *testing.T) {
	folder := t.TempDir()
	windowShot := filepath.Join(folder, "window.png")
	pageShot := filepath.Join(folder, "page.png")
	writePNG(t, windowShot, 280, 560)
	writePNG(t, pageShot, 1280, 800)
	steps := []story.Step{
		{Shot: windowShot, Caption: "The window."},
		{Browser: pageShot, URL: "http://hello.ziti", Caption: "The page."},
		{Command: "status", Output: "ok"},
	}
	page := story.Page{Title: "A page", Summary: "Summary.", Tested: "Tested.",
		Stories: []story.Story{{Anchor: "a", Title: "A story", Who: "Sam.", Steps: steps}}}
	htmlPath := filepath.Join(folder, "index.html")
	err := WriteHTML(page, story.Engineer, htmlPath)
	require.NoError(t, err)
	content, err := os.ReadFile(htmlPath)
	require.NoError(t, err)
	shown := string(content)
	figures := strings.Count(shown, "<figure")
	wideFigures := strings.Count(shown, `<figure class="wide">`)
	require.Equal(t, 3, figures)
	require.Equal(t, 2, wideFigures)
	require.Regexp(t, `<figure>\s*<figcaption>.*</figcaption>\s*<div class="window"><img src="data:image/png;base64,`,
		shown)
	require.Regexp(t, `<figure class="wide">\s*<figcaption>.*</figcaption>\s*`+
		`<div class="browser"><div class="bar">\s*(<svg .*</svg>\s*){3}<span class="addr">http://hello.ziti</span></div>`,
		shown)
	require.Regexp(t, `<figure class="wide">\s*<figcaption>.*</figcaption>\s*<div class="term"><div class="bar">`, shown)
}

func windowShotSpansTheFewestColumnsThatHoldItsWidth(t *testing.T) {
	folder := t.TempDir()
	widths := []int{300, 301, 658, 659, 1280}
	var steps []story.Step
	for _, width := range widths {
		shotPath := filepath.Join(folder, fmt.Sprintf("window-%d.png", width))
		writePNG(t, shotPath, width, 560)
		steps = append(steps, story.Step{Shot: shotPath, Caption: fmt.Sprintf("The %d px window.", width)})
	}
	page := story.Page{Title: "A page", Summary: "Summary.", Tested: "Tested.",
		Stories: []story.Story{{Anchor: "a", Title: "A story", Who: "Sam.", Steps: steps}}}
	htmlPath := filepath.Join(folder, "index.html")
	err := WriteHTML(page, story.Engineer, htmlPath)
	require.NoError(t, err)
	content, err := os.ReadFile(htmlPath)
	require.NoError(t, err)

	figureTags := regexp.MustCompile(`<figure[^>]*>`).FindAllString(string(content), -1)

	want := []string{`<figure>`, `<figure class="span-2">`, `<figure class="span-2">`, `<figure class="wide">`,
		`<figure class="wide">`}
	require.Equal(t, want, figureTags)
}

func windowShotHasNoAddedTitleBar(t *testing.T) {
	folder := t.TempDir()
	shotPath := filepath.Join(folder, "window.png")
	writePNG(t, shotPath, 280, 560)
	steps := []story.Step{
		{Shot: shotPath, Window: "Notepad", Caption: "The named window."},
		{Shot: shotPath, Caption: "The window of a story file, which names none."},
	}
	page := story.Page{Title: "A page", Summary: "Summary.", Tested: "Tested.",
		Stories: []story.Story{{Anchor: "a", Title: "A story", Who: "Sam.", Steps: steps}}}
	htmlPath := filepath.Join(folder, "index.html")
	err := WriteHTML(page, story.Engineer, htmlPath)
	require.NoError(t, err)
	content, err := os.ReadFile(htmlPath)
	require.NoError(t, err)
	shown := string(content)

	require.Equal(t, 2, strings.Count(shown, `<div class="window"><img`))
	require.NotContains(t, shown, "Notepad")
}

func onlyALogCardHasTheVerboseBox(t *testing.T) {
	folder := t.TempDir()
	steps := []story.Step{
		{Log: "app.log", Lines: []story.LogLine{{Text: "started"}}, Caption: "The app starts."},
		{Command: "status", Output: "ok"},
	}
	page := story.Page{Title: "A page", Summary: "Summary.", Tested: "Tested.",
		Stories: []story.Story{{Anchor: "a", Title: "A story", Who: "Sam.", Steps: steps}}}
	htmlPath := filepath.Join(folder, "index.html")
	err := WriteHTML(page, story.Engineer, htmlPath)
	require.NoError(t, err)
	content, err := os.ReadFile(htmlPath)
	require.NoError(t, err)
	shown := string(content)

	require.Equal(t, 1, strings.Count(shown, `<label class="verbose"><input type="checkbox">Verbose</label>`))
	require.Contains(t, shown, `<div class="bar"><span>app.log</span><label class="verbose">`)
	require.Contains(t, shown, `<div class="bar"><span>status</span></div>`)
}

func shotThatIsNoImageFailsWithItsPath(t *testing.T) {
	folder := t.TempDir()
	brokenShot := filepath.Join(folder, "broken.png")
	require.NoError(t, os.WriteFile(brokenShot, []byte("not an image"), 0o644))
	page := story.Page{Title: "A page", Summary: "Summary.", Tested: "Tested.",
		Stories: []story.Story{{Anchor: "a", Title: "A story", Who: "Sam.",
			Steps: []story.Step{{Shot: brokenShot, Caption: "The window."}}}}}

	err := WriteHTML(page, story.Engineer, filepath.Join(folder, "index.html"))

	require.ErrorContains(t, err, "read the size of "+brokenShot)
}

func TestLogCardLayout(t *testing.T) {
	t.Run("longTimeStaysOnOneLineBesideItsWrappedText", longTimeStaysOnOneLineBesideItsWrappedText)
	t.Run("checkingVerboseShowsEveryLine", checkingVerboseShowsEveryLine)
	t.Run("checkedVerboseScrollsALongLogInsideItsCard", checkedVerboseScrollsALongLogInsideItsCard)
}

func TestWindowShotLayout(t *testing.T) {
	t.Run("narrowWindowShotIsDrawnAtItsOwnSize", narrowWindowShotIsDrawnAtItsOwnSize)
}

func TestStoryCollapse(t *testing.T) {
	t.Run("onlyTheFirstStoryIsOpen", onlyTheFirstStoryIsOpen)
	t.Run("storyLinkOpensItsStory", storyLinkOpensItsStory)
	t.Run("printedPageHoldsEveryStory", printedPageHoldsEveryStory)
}

func threeStories() []story.Story {
	steps := []story.Step{{Command: "status", Output: "ok"}}
	return []story.Story{
		{Anchor: "first", Title: "First story", Who: "Sam.", Steps: steps},
		{Anchor: "second", Title: "Second story", Who: "Sam.", Steps: steps},
		{Anchor: "third", Title: "Third story", Who: "Sam.", Steps: steps},
	}
}

func openThreeStoriesInBrowser(t *testing.T) context.Context {
	t.Helper()
	return openStoriesInBrowser(t, threeStories())
}

func onlyTheFirstStoryIsOpen(t *testing.T) {
	browserContext := openThreeStoriesInBrowser(t)

	openStates, err := chromedp.Run(browserContext, chromedp.Evaluate[[]bool](
		`Array.from(document.querySelectorAll("details.story"), (story) => story.open)`))
	require.NoError(t, err)

	require.Equal(t, []bool{true, false, false}, openStates)
}

func storyLinkOpensItsStory(t *testing.T) {
	browserContext := openThreeStoriesInBrowser(t)

	require.NoError(t, chromedp.Do(browserContext, chromedp.Click(chromedp.CSS(`nav a[href="#third"]`))))
	openStates, err := chromedp.Run(browserContext, chromedp.Evaluate[[]bool](
		`Array.from(document.querySelectorAll("details.story"), (story) => story.open)`))
	require.NoError(t, err)

	require.Equal(t, []bool{true, false, true}, openStates)
}
func printedPageHoldsEveryStory(t *testing.T) {
	browserContext := openThreeStoriesInBrowser(t)
	collapsedHeight, err := chromedp.Run(browserContext,
		chromedp.Evaluate[float64](`document.documentElement.getBoundingClientRect().height`))
	require.NoError(t, err)
	folder := t.TempDir()
	htmlPath := filepath.Join(folder, "index.html")
	page := story.Page{Title: "A page", Summary: "Summary.", Tested: "Tested.", Stories: threeStories()}
	require.NoError(t, WriteHTML(page, story.Engineer, htmlPath))
	pdfPath := filepath.Join(folder, "stories.pdf")
	pngPath := filepath.Join(folder, "page.png")

	require.NoError(t, PrintPDFAndShootPNG(htmlPath, pdfPath, pngPath))
	printed, err := os.ReadFile(pdfPath)
	require.NoError(t, err)
	pageBoxes := regexp.MustCompile(`/MediaBox \[0 0 [\d.]+ ([\d.]+)\]`).FindAllSubmatch(printed, -1)
	shot, err := os.ReadFile(pngPath)
	require.NoError(t, err)
	shotSize, err := png.DecodeConfig(bytes.NewReader(shot))
	require.NoError(t, err)

	require.Len(t, pageBoxes, 1, "the PDF is one page")
	var pagePoints float64
	_, err = fmt.Sscan(string(pageBoxes[0][1]), &pagePoints)
	require.NoError(t, err)
	require.InDelta(t, float64(shotSize.Height), pagePoints*96/72, 2, "the PDF page is as tall as page.png")
	// Two more open stories, each with its 36 px top padding and a command card, add well over 100 px.
	require.Greater(t, float64(shotSize.Height), collapsedHeight+100)
}

func TestColorScheme(t *testing.T) {
	t.Run("darkSchemeDrawsTheDarkPage", darkSchemeDrawsTheDarkPage)
	t.Run("printKeepsTheLightPageUnderTheDarkScheme", printKeepsTheLightPageUnderTheDarkScheme)
}

// emulateDarkScheme sets prefers-color-scheme to dark, with media as the emulated media type ("" keeps screen).
func emulateDarkScheme(media string) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Media: media,
			Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: "dark"}}})
		return err
	})
}

func darkSchemeDrawsTheDarkPage(t *testing.T) {
	browserContext := openInBrowser(t, []story.Step{{Command: "status", Output: "ok"}})

	require.NoError(t, chromedp.Do(browserContext, emulateDarkScheme("")))
	background, err := chromedp.Run(browserContext, chromedp.Evaluate[string](`getComputedStyle(document.body).backgroundColor`))
	require.NoError(t, err)

	require.Equal(t, "rgb(13, 17, 23)", background)
}

func printKeepsTheLightPageUnderTheDarkScheme(t *testing.T) {
	browserContext := openInBrowser(t, []story.Step{{Command: "status", Output: "ok"}})

	require.NoError(t, chromedp.Do(browserContext, emulateDarkScheme("print")))
	background, err := chromedp.Run(browserContext, chromedp.Evaluate[string](`getComputedStyle(document.body).backgroundColor`))
	require.NoError(t, err)

	require.Equal(t, "rgb(255, 255, 255)", background)
}

// openInBrowser renders steps as one story and opens the page in a headless browser 1100 px wide, the width of the PDF.
func openInBrowser(t *testing.T, steps []story.Step) context.Context {
	t.Helper()
	return openStoriesInBrowser(t, []story.Story{{Anchor: "a", Title: "A story", Who: "Sam.", Steps: steps}})
}

// openStoriesInBrowser renders stories as one page and opens it in a headless browser 1100 px wide.
func openStoriesInBrowser(t *testing.T, stories []story.Story) context.Context {
	t.Helper()
	page := story.Page{Title: "A page", Summary: "Summary.", Tested: "Tested.", Stories: stories}
	htmlPath := filepath.Join(t.TempDir(), "index.html")
	require.NoError(t, WriteHTML(page, story.Engineer, htmlPath))
	allocatorContext, cancelAllocator := browser.NewAllocator(nil)
	t.Cleanup(cancelAllocator)
	browserContext, cancelBrowser := chromedp.NewContext(allocatorContext)
	t.Cleanup(cancelBrowser)
	fileURL := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(htmlPath)}
	require.NoError(t, chromedp.Do(browserContext, chromedp.EmulateViewport(1100, 800), chromedp.Navigate(fileURL.String())))
	return browserContext
}

func checkingVerboseShowsEveryLine(t *testing.T) {
	lines := []story.LogLine{
		{Time: "10:00:01", Text: "GET / 200"},
		{Time: "10:00:02", Text: "POST /signup 422", Mark: story.MarkFailed},
		{Text: "a line the match does not fit"},
		{Time: "10:00:03", Text: "POST /signup 201", Mark: story.MarkOK},
	}
	browserContext := openInBrowser(t, []story.Step{{Log: "server.log", Lines: lines, Caption: "The server logs it."}})
	shownLines := `Array.from(document.querySelectorAll(".term li"))
		.filter((line) => line.offsetParent !== null).map((line) => line.lastElementChild.innerText)`

	markedLines, err := chromedp.Run(browserContext, chromedp.Evaluate[[]string](shownLines))
	require.NoError(t, err)
	require.NoError(t, chromedp.Do(browserContext, chromedp.Click(chromedp.CSS(".verbose input"))))
	verboseLines, err := chromedp.Run(browserContext, chromedp.Evaluate[[]string](shownLines))
	require.NoError(t, err)

	require.Equal(t, []string{"POST /signup 422", "POST /signup 201"}, markedLines)
	require.Len(t, verboseLines, 4)
}

func checkedVerboseScrollsALongLogInsideItsCard(t *testing.T) {
	var lines []story.LogLine
	for second := range 40 {
		lines = append(lines, story.LogLine{Time: fmt.Sprintf("10:00:%02d", second), Text: "GET / 200"})
	}
	lines[39].Mark = story.MarkOK
	browserContext := openInBrowser(t, []story.Step{{Log: "server.log", Lines: lines, Caption: "The server logs it."}})
	lineArea := `(() => { const area = document.querySelector(".term ol");
		return [area.clientHeight, area.scrollHeight]; })()`

	markedArea, err := chromedp.Run(browserContext, chromedp.Evaluate[[]float64](lineArea))
	require.NoError(t, err)
	require.NoError(t, chromedp.Do(browserContext, chromedp.Click(chromedp.CSS(".verbose input"))))
	verboseArea, err := chromedp.Run(browserContext, chromedp.Evaluate[[]float64](lineArea))
	require.NoError(t, err)

	require.Less(t, markedArea[0], 60.0, "unchecked, the card holds only its one marked line")
	require.Equal(t, markedArea[0], markedArea[1])
	require.LessOrEqual(t, verboseArea[0], 300.0)
	require.Greater(t, verboseArea[1], verboseArea[0], "checked, the 40 lines scroll inside the card")
}

func narrowWindowShotIsDrawnAtItsOwnSize(t *testing.T) {
	shotPath := filepath.Join(t.TempDir(), "window.png")
	writePNG(t, shotPath, 400, 560)
	browserContext := openInBrowser(t, []story.Step{{Shot: shotPath, Caption: "The window."}})

	drawnWidth, err := chromedp.Run(browserContext, chromedp.Evaluate[float64](
		`document.querySelector("figure img").getBoundingClientRect().width`))
	require.NoError(t, err)

	require.Equal(t, 400.0, drawnWidth)
}

func longTimeStaysOnOneLineBesideItsWrappedText(t *testing.T) {
	lines := []story.LogLine{{Time: "2026-12-10T18:21:04.576Z", Text: strings.Repeat("tunnel connected ", 20),
		Mark: story.MarkOK}}
	browserContext := openInBrowser(t, []story.Step{{Log: "tunnel.log", Lines: lines, Caption: "The tunnel connects."}})

	timeLines, err := chromedp.Run(browserContext, chromedp.Evaluate[int](linesOf(".term .time")))
	require.NoError(t, err)
	textLines, err := chromedp.Run(browserContext, chromedp.Evaluate[int](linesOf(".term .time + span")))
	require.NoError(t, err)

	require.Equal(t, 1, timeLines)
	require.Greater(t, textLines, 1)
}

// linesOf is a script counting the lines the text of the element at selector takes, as the distinct tops of its
// text's boxes: a grid item stretches to its row, so the element's own height says nothing.
func linesOf(selector string) string {
	return `(() => { const range = document.createRange();
		range.selectNodeContents(document.querySelector("` + selector + `"));
		return new Set(Array.from(range.getClientRects(), (box) => Math.round(box.top))).size; })()`
}
