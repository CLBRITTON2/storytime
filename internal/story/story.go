package story

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Audience string

const (
	Engineer Audience = "engineer"
	Overview Audience = "overview"
)

type StepKind string

const (
	ShotStep    StepKind = "shot"
	BrowserStep StepKind = "browser"
	LogStep     StepKind = "log"
	CommandStep StepKind = "command"
)

type Mark string

const (
	Unmarked   Mark = ""
	MarkOK     Mark = "ok"
	MarkFailed Mark = "failed"
)

type Page struct {
	Title   string
	Summary string
	Tested  string
	Stories []Story
}

type pageFile struct {
	Title   string   `yaml:"title"`
	Summary string   `yaml:"summary"`
	Tested  string   `yaml:"tested"`
	Stories []string `yaml:"stories"`
}

type Story struct {
	// Anchor is the story file's name without its extension, the id its card gets on the page.
	Anchor string `yaml:"-"`
	Title  string `yaml:"title"`
	Who    string `yaml:"who"`
	Steps  []Step `yaml:"steps"`
	Under  *Under `yaml:"under"`
}

type Step struct {
	// Shot is relative to the story file until LoadPage makes it absolute.
	Shot string `yaml:"shot"`
	// Browser is a shot of a web page, drawn inside a browser frame that shows URL. Relative like Shot.
	Browser string `yaml:"browser"`
	URL     string `yaml:"url"`
	// Log is the name of the log the lines come from, shown in the bar of the log card.
	Log      string    `yaml:"log"`
	Lines    []LogLine `yaml:"lines"`
	Command  string    `yaml:"command"`
	Output   string    `yaml:"output"`
	Caption  string    `yaml:"caption"`
	Audience Audience  `yaml:"audience"`
}

type LogLine struct {
	Time string `yaml:"time"`
	Text string `yaml:"text"`
	Mark Mark   `yaml:"mark"`
}

type Under struct {
	Text string `yaml:"text"`
}

// StepError's StepNumber counts the story file's steps from 1.
type StepError struct {
	StoryPath  string
	StepNumber int
	Problem    string
}

func (e *StepError) Error() string {
	return fmt.Sprintf("%s: step %d: %s", e.StoryPath, e.StepNumber, e.Problem)
}

func (s Step) Kind() StepKind {
	switch {
	case s.Shot != "":
		return ShotStep
	case s.Browser != "":
		return BrowserStep
	case s.Log != "":
		return LogStep
	default:
		return CommandStep
	}
}

// LoadPage reads the page file and each story it lists, with story paths relative to the page file.
func LoadPage(pagePath string) (Page, error) {
	file, err := decodeYAMLFile[pageFile](pagePath)
	if err != nil {
		return Page{}, err
	}
	page := Page{Title: file.Title, Summary: file.Summary, Tested: file.Tested}
	for _, storyPath := range file.Stories {
		loaded, err := loadStory(filepath.Join(filepath.Dir(pagePath), storyPath))
		if err != nil {
			return Page{}, err
		}
		page.Stories = append(page.Stories, loaded)
	}
	return page, nil
}

func loadStory(storyPath string) (Story, error) {
	loaded, err := decodeYAMLFile[Story](storyPath)
	if err != nil {
		return Story{}, err
	}
	loaded.Anchor = strings.TrimSuffix(filepath.Base(storyPath), filepath.Ext(storyPath))
	for index := range loaded.Steps {
		step := &loaded.Steps[index]
		if problem := stepProblem(*step); problem != "" {
			return Story{}, &StepError{StoryPath: storyPath, StepNumber: index + 1, Problem: problem}
		}
		switch step.Kind() {
		case ShotStep:
			step.Shot, err = imagePath(storyPath, step.Kind(), step.Shot)
		case BrowserStep:
			step.Browser, err = imagePath(storyPath, step.Kind(), step.Browser)
		}
		if err != nil {
			return Story{}, &StepError{StoryPath: storyPath, StepNumber: index + 1, Problem: err.Error()}
		}
	}
	return loaded, nil
}

func imagePath(storyPath string, kind StepKind, relativePath string) (string, error) {
	absolutePath := filepath.Join(filepath.Dir(storyPath), relativePath)
	if _, err := os.Stat(absolutePath); err != nil {
		return "", fmt.Errorf("%s %q cannot be read: %w", kind, relativePath, err)
	}
	return absolutePath, nil
}

func decodeYAMLFile[Decoded pageFile | Story](path string) (Decoded, error) {
	var decoded Decoded
	content, err := os.ReadFile(path)
	if err != nil {
		return decoded, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	decoder.KnownFields(true)
	if err := decoder.Decode(&decoded); err != nil {
		return decoded, fmt.Errorf("%s: %w", path, err)
	}
	return decoded, nil
}

func stepProblem(step Step) string {
	kindsSet := 0
	for _, field := range []string{step.Shot, step.Browser, step.Log, step.Command} {
		if field != "" {
			kindsSet++
		}
	}
	if kindsSet != 1 {
		return "set exactly one of shot, browser, log and command"
	}
	if step.Audience != "" && step.Audience != Engineer && step.Audience != Overview {
		return fmt.Sprintf("audience %q is not %s or %s", step.Audience, Engineer, Overview)
	}
	if step.Kind() == BrowserStep && step.URL == "" {
		return fmt.Sprintf("browser %q has no url", step.Browser)
	}
	if step.Kind() != BrowserStep && step.URL != "" {
		return fmt.Sprintf("url %q is only for a browser step", step.URL)
	}
	for _, line := range step.Lines {
		if line.Mark != Unmarked && line.Mark != MarkOK && line.Mark != MarkFailed {
			return fmt.Sprintf("log line %q has mark %q, a mark is %s or %s", line.Text, line.Mark, MarkOK, MarkFailed)
		}
	}
	captionRequired := step.Kind() != CommandStep
	if captionRequired && strings.TrimSpace(step.Caption) == "" {
		return fmt.Sprintf("%s %q has no caption", step.Kind(), step.Shot+step.Browser+step.Log)
	}
	if sentences := captionSentences(step.Caption); sentences > 2 {
		return fmt.Sprintf("caption has %d sentences, a caption is one or two: %q", sentences, step.Caption)
	}
	return ""
}

// captionSentences counts a sentence at each '.', '!' or '?' followed by a space or the end, outside `code`, so
// `hello.ziti` and 127.0.0.1 end none.
func captionSentences(caption string) int {
	text := strings.TrimSpace(caption)
	sentences := 0
	inCode := false
	endedSentence := true
	for index, character := range text {
		if character == '`' {
			inCode = !inCode
		}
		if inCode {
			endedSentence = false
			continue
		}
		atEnd := index == len(text)-1
		endsSentence := strings.ContainsRune(".!?", character) && (atEnd || text[index+1] == ' ')
		if endsSentence {
			sentences++
			endedSentence = true
		} else if character != ' ' {
			endedSentence = false
		}
	}
	if !endedSentence {
		sentences++
	}
	return sentences
}

func (s Story) ForAudience(audience Audience) Story {
	shown := Story{Anchor: s.Anchor, Title: s.Title, Who: s.Who}
	for _, step := range s.Steps {
		if step.Audience != "" && step.Audience != audience {
			continue
		}
		isImage := step.Kind() == ShotStep || step.Kind() == BrowserStep
		if audience == Overview && !isImage {
			continue
		}
		shown.Steps = append(shown.Steps, step)
	}
	if audience == Engineer {
		shown.Under = s.Under
	}
	return shown
}
