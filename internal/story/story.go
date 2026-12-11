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
	Guide    Audience = "guide"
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
	// Anchor is the id the story's card gets on the page. LoadPage sets it to the story file's name without its
	// extension when the file has none, and storytime run writes the story file's name into each manifest.
	Anchor string `yaml:"anchor,omitempty"`
	Title  string `yaml:"title"`
	Who    string `yaml:"who"`
	Steps  []Step `yaml:"steps"`
	Under  *Under `yaml:"under,omitempty"`
	// Video is the video of the whole run, relative to the story file until LoadPage makes it absolute.
	Video string `yaml:"video,omitempty"`
}

type Step struct {
	// Shot is relative to the story file until LoadPage makes it absolute.
	Shot string `yaml:"shot,omitempty"`
	// Browser is a shot of a web page, drawn inside a browser frame that shows URL. Relative like Shot.
	Browser string `yaml:"browser,omitempty"`
	URL     string `yaml:"url,omitempty"`
	// Window is what the run story's shot named the window by, a part of its title. The page does not show it.
	Window string `yaml:"window,omitempty"`
	// Log is the name of the log the lines come from, shown in the bar of the log card.
	Log      string    `yaml:"log,omitempty"`
	Lines    []LogLine `yaml:"lines,omitempty"`
	Command  string    `yaml:"command,omitempty"`
	Output   string    `yaml:"output,omitempty"`
	Caption  string    `yaml:"caption,omitempty"`
	Audience Audience  `yaml:"audience,omitempty"`
}

type LogLine struct {
	Time string `yaml:"time,omitempty"`
	Text string `yaml:"text"`
	Mark Mark   `yaml:"mark,omitempty"`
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
	if loaded.Anchor == "" {
		loaded.Anchor = AnchorOf(storyPath)
	}
	if loaded.Video != "" {
		loaded.Video, err = readablePath(storyPath, "video", loaded.Video)
		if err != nil {
			return Story{}, fmt.Errorf("%s: %w", storyPath, err)
		}
	}
	for index := range loaded.Steps {
		step := &loaded.Steps[index]
		if problem := stepProblem(*step); problem != "" {
			return Story{}, &StepError{StoryPath: storyPath, StepNumber: index + 1, Problem: problem}
		}
		switch step.Kind() {
		case ShotStep:
			step.Shot, err = readablePath(storyPath, string(step.Kind()), step.Shot)
		case BrowserStep:
			step.Browser, err = readablePath(storyPath, string(step.Kind()), step.Browser)
		}
		if err != nil {
			return Story{}, &StepError{StoryPath: storyPath, StepNumber: index + 1, Problem: err.Error()}
		}
	}
	return loaded, nil
}

func AnchorOf(storyPath string) string {
	return strings.TrimSuffix(filepath.Base(storyPath), filepath.Ext(storyPath))
}

// readablePath names the file by field, the story file's field that holds relativePath, in its error.
func readablePath(storyPath string, field string, relativePath string) (string, error) {
	absolutePath := filepath.Join(filepath.Dir(storyPath), relativePath)
	if _, err := os.Stat(absolutePath); err != nil {
		return "", fmt.Errorf("%s %q cannot be read: %w", field, relativePath, err)
	}
	return absolutePath, nil
}

func decodeYAMLFile[Decoded pageFile | Story | RunStory | namedActions](path string) (Decoded, error) {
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
	if problem := audienceProblem(step.Audience); problem != "" {
		return problem
	}
	if step.Kind() == BrowserStep && step.URL == "" {
		return fmt.Sprintf("browser %q has no url", step.Browser)
	}
	if step.Kind() != BrowserStep && step.URL != "" {
		return fmt.Sprintf("url %q is only for a browser step", step.URL)
	}
	if step.Kind() != ShotStep && step.Window != "" {
		return fmt.Sprintf("window %q is only for a shot step", step.Window)
	}
	for _, line := range step.Lines {
		if line.Mark != Unmarked && line.Mark != MarkOK && line.Mark != MarkFailed {
			return fmt.Sprintf("log line %q has mark %q, a mark is %s or %s", line.Text, line.Mark, MarkOK, MarkFailed)
		}
	}
	return captionProblem(step.Kind(), step.Shot+step.Browser+step.Log, step.Caption)
}

func audienceProblem(audience Audience) string {
	if audience != "" && audience != Engineer && audience != Guide && audience != Overview {
		return fmt.Sprintf("audience %q is not %s, %s or %s", audience, Engineer, Guide, Overview)
	}
	return ""
}

// captionProblem names subject, what the step shows, in the message for a missing caption.
func captionProblem(kind StepKind, subject string, caption string) string {
	captionRequired := kind != CommandStep
	if captionRequired && strings.TrimSpace(caption) == "" {
		return fmt.Sprintf("%s %q has no caption", kind, subject)
	}
	if sentences := captionSentences(caption); sentences > 2 {
		return fmt.Sprintf("caption has %d sentences, a caption is one or two: %q", sentences, caption)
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

// A step marked guide also shows on the engineer page.
func (s Story) ForAudience(audience Audience) Story {
	shown := Story{Anchor: s.Anchor, Title: s.Title, Who: s.Who, Video: s.Video}
	for _, step := range s.Steps {
		markedGuide := step.Audience == Guide
		markedForAnother := step.Audience != "" && step.Audience != audience
		shownToEngineers := markedGuide && audience == Engineer
		if markedForAnother && !shownToEngineers {
			continue
		}
		isImage := step.Kind() == ShotStep || step.Kind() == BrowserStep
		if audience == Overview && !isImage {
			continue
		}
		if audience == Guide && !isImage && !markedGuide {
			continue
		}
		shown.Steps = append(shown.Steps, step)
	}
	if audience == Engineer {
		shown.Under = s.Under
	}
	return shown
}
