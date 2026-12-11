package render

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html"
	"html/template"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/CLBRITTON2/storytime/internal/story"
)

//go:embed page.html.tmpl
var pageTemplateText string

var pageTemplate = template.Must(template.New("page").Parse(pageTemplateText))

type pageView struct {
	Title   string
	Summary []template.HTML
	Tested  []template.HTML
	Stories []storyCard
}

type storyCard struct {
	Anchor string
	Title  string
	Who    template.HTML
	Steps  []stepCard
	Under  template.HTML
	// Video is the file name of the story's video in the page's folder, empty when the story has none.
	Video string
}

type stepCard struct {
	Number        int
	Image         template.URL
	Columns       int
	URL           string
	Bar           string
	HasVerboseBox bool
	Lines         []story.LogLine
	Caption       template.HTML
}

// WriteHTML writes the page for audience, with each shot inlined as a data URL. A story's video is not inlined: the
// page points at VideoFileName next to it.
func WriteHTML(page story.Page, audience story.Audience, htmlPath string) error {
	view := pageView{Title: page.Title, Summary: proseParagraphs(page.Summary),
		Tested: proseParagraphs(page.Tested)}
	for _, fullStory := range page.Stories {
		audienceStory := fullStory.ForAudience(audience)
		card := storyCard{Anchor: audienceStory.Anchor, Title: audienceStory.Title, Who: proseHTML(audienceStory.Who)}
		if audienceStory.Under != nil {
			card.Under = proseHTML(audienceStory.Under.Text)
		}
		if audienceStory.Video != "" {
			card.Video = VideoFileName(audienceStory)
		}
		for index, step := range audienceStory.Steps {
			stepShown, err := stepCardOf(step, index+1)
			if err != nil {
				return fmt.Errorf("story %q: %w", audienceStory.Title, err)
			}
			card.Steps = append(card.Steps, stepShown)
		}
		view.Stories = append(view.Stories, card)
	}
	var rendered strings.Builder
	if err := pageTemplate.Execute(&rendered, view); err != nil {
		return fmt.Errorf("render %s: %w", htmlPath, err)
	}
	return os.WriteFile(htmlPath, []byte(rendered.String()), 0o644)
}

func stepCardOf(step story.Step, number int) (stepCard, error) {
	card := stepCard{Number: number, Columns: 3, Caption: proseHTML(step.Caption)}
	var err error
	switch step.Kind() {
	case story.ShotStep:
		card.Image, card.Columns, err = windowShot(step.Shot)
	case story.BrowserStep:
		var content []byte
		content, err = os.ReadFile(step.Browser)
		card.Image = dataURL(step.Browser, content)
		card.URL = step.URL
	case story.LogStep:
		card.Bar = step.Log
		card.HasVerboseBox = true
		card.Lines = step.Lines
	case story.CommandStep:
		card.Bar = step.Command
		for _, line := range strings.Split(strings.TrimRight(step.Output, "\n"), "\n") {
			card.Lines = append(card.Lines, story.LogLine{Text: line})
		}
	}
	if err != nil {
		return stepCard{}, fmt.Errorf("step %d: %w", number, err)
	}
	return card, nil
}

// VideoFileName is the name the story's video has next to the page: the story's anchor, so stories do not share one.
func VideoFileName(shown story.Story) string {
	return shown.Anchor + filepath.Ext(shown.Video)
}

func dataURL(imagePath string, content []byte) template.URL {
	mediaType := mime.TypeByExtension(filepath.Ext(imagePath))
	return template.URL("data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(content))
}

// A shot wider than the whole row is the one drawn smaller than its own size.
func windowShot(shotPath string) (template.URL, int, error) {
	content, err := os.ReadFile(shotPath)
	if err != nil {
		return "", 0, err
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil {
		return "", 0, fmt.Errorf("read the size of %s: %w", shotPath, err)
	}
	columns := 1
	// page.html.tmpl lays out a 1056 px row as three 340 px columns with 18 px gaps, and a step's first 40 px hold
	// its number and timeline: a shot has 300 px in one column, 658 px in two and 1016 px in the whole row.
	for columns < 3 && size.Width > columns*340+(columns-1)*18-40 {
		columns++
	}
	return dataURL(shotPath, content), columns, nil
}

func proseHTML(text string) template.HTML {
	var built strings.Builder
	for index, part := range strings.Split(strings.TrimSpace(text), "`") {
		if index%2 == 1 {
			built.WriteString("<code>" + html.EscapeString(part) + "</code>")
		} else {
			built.WriteString(html.EscapeString(part))
		}
	}
	return template.HTML(built.String())
}

func proseParagraphs(text string) []template.HTML {
	var paragraphs []template.HTML
	for _, paragraph := range strings.Split(strings.TrimSpace(text), "\n\n") {
		paragraphs = append(paragraphs, proseHTML(paragraph))
	}
	return paragraphs
}
