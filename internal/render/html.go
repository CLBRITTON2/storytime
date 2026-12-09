package render

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"html"
	"html/template"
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
}

type stepCard struct {
	Number  int
	Image   template.URL
	URL     string
	Bar     string
	Lines   []story.LogLine
	Caption template.HTML
}

// WriteHTML writes the page for audience as one file, with each shot inlined as a data URL.
func WriteHTML(page story.Page, audience story.Audience, htmlPath string) error {
	view := pageView{Title: page.Title, Summary: proseParagraphs(page.Summary), Tested: proseParagraphs(page.Tested)}
	for _, fullStory := range page.Stories {
		audienceStory := fullStory.ForAudience(audience)
		card := storyCard{Anchor: audienceStory.Anchor, Title: audienceStory.Title, Who: proseHTML(audienceStory.Who)}
		if audienceStory.Under != nil {
			card.Under = proseHTML(audienceStory.Under.Text)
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
	card := stepCard{Number: number, Caption: proseHTML(step.Caption)}
	var err error
	switch step.Kind() {
	case story.ShotStep:
		card.Image, err = dataURL(step.Shot)
	case story.BrowserStep:
		card.Image, err = dataURL(step.Browser)
		card.URL = step.URL
	case story.LogStep:
		card.Bar = step.Log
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

func dataURL(imagePath string) (template.URL, error) {
	content, err := os.ReadFile(imagePath)
	if err != nil {
		return "", err
	}
	mediaType := mime.TypeByExtension(filepath.Ext(imagePath))
	return template.URL("data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(content)), nil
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
