package story

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

type RunStory struct {
	Title string `yaml:"title"`
	Who   string `yaml:"who"`
	// Shell is the command line each setup, teardown and command action is appended to, as one last argument.
	Shell []string `yaml:"shell"`
	// Drivers maps a driver's name to the command line that starts it, run in the story file's folder.
	Drivers map[string][]string `yaml:"drivers"`
	// Actions is the file of named action lists that a use action runs, relative to the story file.
	Actions  string    `yaml:"actions"`
	Setup    []string  `yaml:"setup"`
	Teardown []string  `yaml:"teardown"`
	Steps    []RunStep `yaml:"steps"`
	Under    *Under    `yaml:"under"`
}

type RunStep struct {
	// Driver names the driver the step's driver actions go to. LoadRunStory fills it in when the story has one driver.
	Driver string   `yaml:"driver"`
	Do     []Action `yaml:"do"`
	// Expect is text that must be in what the step's last action captured.
	Expect   string   `yaml:"expect"`
	Caption  string   `yaml:"caption"`
	Audience Audience `yaml:"audience"`
}

type Action struct {
	Click   *Control     `yaml:"click"`
	Type    *TypedText   `yaml:"type"`
	Pick    *PickedItem  `yaml:"pick"`
	Shot    *WindowShot  `yaml:"shot"`
	Browse  *PageVisit   `yaml:"browse"`
	Log     *LogExcerpt  `yaml:"log"`
	Command string       `yaml:"command"`
	Console *ConsoleUser `yaml:"console"`
	Open    *PageOpen    `yaml:"open"`
	Use     *ActionUse   `yaml:"use"`
}

type PageOpen struct {
	URL string `yaml:"url" json:"url"`
}

// ConsoleUser moves the Windows session of User, signed in already, to the screen.
type ConsoleUser struct {
	User string `yaml:"user" json:"user"`
}

// ActionUse stands for the actions named Name in the story's actions file, each ${key} in them replaced by With's
// value for key.
type ActionUse struct {
	Name string            `yaml:"name"`
	With map[string]string `yaml:"with"`
}

// namedActions is an actions file: each name holds a list of actions.
type namedActions map[string]yaml.Node

type Control struct {
	Window string `yaml:"window" json:"window"`
	ID     string `yaml:"id" json:"id"`
	Name   string `yaml:"name" json:"name"`
}

// TypedText replaces the control's text with Text, typed key by key.
type TypedText struct {
	Control `yaml:",inline"`
	Text    string `yaml:"text" json:"text"`
}

type PickedItem struct {
	Control `yaml:",inline"`
	Item    string `yaml:"item" json:"item"`
}

type WindowShot struct {
	Window string `yaml:"window" json:"window"`
	// Crop is in the window's pixels, from its top left corner. A shot with no Crop takes the whole window.
	Crop *Rectangle `yaml:"crop" json:"crop"`
}

type Rectangle struct {
	X      int `yaml:"x" json:"x"`
	Y      int `yaml:"y" json:"y"`
	Width  int `yaml:"width" json:"width"`
	Height int `yaml:"height" json:"height"`
}

type PageVisit struct {
	URL    string `yaml:"url"`
	Width  int64  `yaml:"width"`
	Height int64  `yaml:"height"`
}

// LogExcerpt is the lines of File that match Match. A named group `time` in Match fills the line's time column and
// a named group `text` its text. A line that matches OK is marked ok, one that matches Failed is marked failed.
type LogExcerpt struct {
	File   string `yaml:"file"`
	Name   string `yaml:"name"`
	Match  string `yaml:"match"`
	OK     string `yaml:"ok"`
	Failed string `yaml:"failed"`
}

type ActionName string

const (
	ClickAction   ActionName = "click"
	TypeAction    ActionName = "type"
	PickAction    ActionName = "pick"
	ShotAction    ActionName = "shot"
	BrowseAction  ActionName = "browse"
	LogAction     ActionName = "log"
	CommandAction ActionName = "command"
	ConsoleAction ActionName = "console"
	OpenAction    ActionName = "open"
)

// Name is the action's key in the story file, the first one set.
func (a Action) Name() ActionName {
	switch {
	case a.Click != nil:
		return ClickAction
	case a.Type != nil:
		return TypeAction
	case a.Pick != nil:
		return PickAction
	case a.Shot != nil:
		return ShotAction
	case a.Browse != nil:
		return BrowseAction
	case a.Log != nil:
		return LogAction
	case a.Console != nil:
		return ConsoleAction
	case a.Open != nil:
		return OpenAction
	default:
		return CommandAction
	}
}

func (a Action) StepKind() (StepKind, bool) {
	switch a.Name() {
	case ShotAction:
		return ShotStep, true
	case BrowseAction:
		return BrowserStep, true
	case LogAction:
		return LogStep, true
	case CommandAction:
		return CommandStep, true
	default:
		return "", false
	}
}

func LoadRunStory(storyPath string) (RunStory, error) {
	loaded, err := decodeYAMLFile[RunStory](storyPath)
	if err != nil {
		return RunStory{}, err
	}
	actions := namedActions{}
	if loaded.Actions != "" {
		actions, err = decodeYAMLFile[namedActions](filepath.Join(filepath.Dir(storyPath), loaded.Actions))
		if err != nil {
			return RunStory{}, err
		}
	}
	hasCommands := len(loaded.Setup) > 0 || len(loaded.Teardown) > 0
	for index, step := range loaded.Steps {
		expanded, problem := expandUses(step.Do, actions)
		if problem != "" {
			return RunStory{}, &StepError{StoryPath: storyPath, StepNumber: index + 1, Problem: problem}
		}
		step.Do = expanded
		if step.Driver == "" && len(loaded.Drivers) == 1 {
			for name := range loaded.Drivers {
				step.Driver = name
			}
		}
		loaded.Steps[index] = step
		if problem := runStepProblem(step, loaded); problem != "" {
			return RunStory{}, &StepError{StoryPath: storyPath, StepNumber: index + 1, Problem: problem}
		}
		for _, action := range step.Do {
			hasCommands = hasCommands || action.Name() == CommandAction
		}
	}
	if hasCommands && len(loaded.Shell) == 0 {
		return RunStory{}, fmt.Errorf("%s: setup, teardown and command run through shell, and the story sets none", storyPath)
	}
	return loaded, nil
}

func runStepProblem(step RunStep, runStory RunStory) string {
	if len(step.Do) == 0 {
		return "do lists no action"
	}
	if _, known := runStory.Drivers[step.Driver]; step.Driver != "" && !known {
		return fmt.Sprintf("driver %q is not one of the story's drivers", step.Driver)
	}
	for index, action := range step.Do {
		if problem := actionProblem(action); problem != "" {
			return fmt.Sprintf("action %d: %s", index+1, problem)
		}
		name := action.Name()
		needsDriver := slices.Contains([]ActionName{ClickAction, TypeAction, PickAction, ShotAction, ConsoleAction, OpenAction}, name)
		if needsDriver && len(runStory.Drivers) == 0 {
			return fmt.Sprintf("action %d: %s needs a driver, and the story names none", index+1, action.Name())
		}
		if needsDriver && step.Driver == "" {
			return fmt.Sprintf("action %d: %s needs a driver, and the step names none of the story's %d drivers", index+1,
				action.Name(), len(runStory.Drivers))
		}
		_, makesCard := action.StepKind()
		isLast := index == len(step.Do)-1
		takesCardEarly := makesCard && action.Name() != CommandAction
		if takesCardEarly && !isLast {
			return fmt.Sprintf("action %d: %s comes before the last action, and only the last one makes the step's card", index+1, action.Name())
		}
	}
	last := step.Do[len(step.Do)-1]
	kind, makesCard := last.StepKind()
	if !makesCard {
		return fmt.Sprintf("the last action is %s, and a step ends in shot, browse, log or command", last.Name())
	}
	if problem := audienceProblem(step.Audience); problem != "" {
		return problem
	}
	return captionProblem(kind, actionSubject(last), step.Caption)
}

func expandUses(listed []Action, actions namedActions) ([]Action, string) {
	var expanded []Action
	for index, action := range listed {
		if action.Use == nil {
			expanded = append(expanded, action)
			continue
		}
		if setCount(action) != 1 {
			return nil, fmt.Sprintf("action %d: %s", index+1, oneActionProblem)
		}
		used, problem := usedActions(*action.Use, actions)
		if problem != "" {
			return nil, fmt.Sprintf("action %d: use %q: %s", index+1, action.Use.Name, problem)
		}
		expanded = append(expanded, used...)
	}
	return expanded, ""
}

func usedActions(use ActionUse, actions namedActions) ([]Action, string) {
	template, found := actions[use.Name]
	if !found {
		return nil, "the story's actions file has no action of that name"
	}
	templateText, err := yaml.Marshal(&template)
	if err != nil {
		return nil, err.Error()
	}
	var replacements []string
	for key, value := range use.With {
		if !strings.Contains(string(templateText), "${"+key+"}") {
			return nil, fmt.Sprintf("with sets %s, and the action has no ${%s}", key, key)
		}
		replacements = append(replacements, "${"+key+"}", value)
	}
	filled := filledNode(template, strings.NewReplacer(replacements...))
	filledText, err := yaml.Marshal(&filled)
	if err != nil {
		return nil, err.Error()
	}
	if unfilled := regexp.MustCompile(`\$\{[^}]*\}`).Find(filledText); unfilled != nil {
		return nil, fmt.Sprintf("with sets no value for %s", unfilled)
	}
	var used []Action
	decoder := yaml.NewDecoder(bytes.NewReader(filledText))
	decoder.KnownFields(true)
	if err := decoder.Decode(&used); err != nil {
		return nil, err.Error()
	}
	for _, action := range used {
		if action.Use != nil {
			return nil, fmt.Sprintf("it uses %q, and a named action cannot use another", action.Use.Name)
		}
	}
	return used, ""
}

// filledNode is a copy of node with replacer applied to each scalar. A scalar the replacer changed loses its tag and
// quotes, so it resolves again: a '${width}' that became 640 decodes as a number.
func filledNode(node yaml.Node, replacer *strings.Replacer) yaml.Node {
	filled := node
	filled.Content = nil
	for _, child := range node.Content {
		filledChild := filledNode(*child, replacer)
		filled.Content = append(filled.Content, &filledChild)
	}
	if node.Kind == yaml.ScalarNode {
		filled.Value = replacer.Replace(node.Value)
		if filled.Value != node.Value {
			filled.Tag = ""
			filled.Style = 0
		}
	}
	return filled
}

func actionSubject(action Action) string {
	switch action.Name() {
	case ShotAction:
		return action.Shot.Window
	case BrowseAction:
		return action.Browse.URL
	case LogAction:
		return action.Log.Name
	default:
		return action.Command
	}
}

const oneActionProblem = "set exactly one of click, type, pick, shot, browse, log, command, console, open and use"

func setCount(action Action) int {
	set := 0
	for _, isSet := range []bool{action.Click != nil, action.Type != nil, action.Pick != nil, action.Shot != nil,
		action.Browse != nil, action.Log != nil, action.Command != "", action.Console != nil, action.Open != nil,
		action.Use != nil} {
		if isSet {
			set++
		}
	}
	return set
}

func actionProblem(action Action) string {
	if setCount(action) != 1 {
		return oneActionProblem
	}
	switch action.Name() {
	case ClickAction:
		return controlProblem(*action.Click)
	case TypeAction:
		return controlProblem(action.Type.Control)
	case PickAction:
		if action.Pick.Item == "" {
			return "pick has no item"
		}
		picksInAnyComboBox := action.Pick.Window != "" && action.Pick.ID == "" && action.Pick.Name == ""
		if picksInAnyComboBox {
			return ""
		}
		return controlProblem(action.Pick.Control)
	case ShotAction:
		if action.Shot.Window == "" {
			return "shot has no window"
		}
		if crop := action.Shot.Crop; crop != nil && (crop.Width <= 0 || crop.Height <= 0) {
			return fmt.Sprintf("shot crop is %d by %d, and both must be above 0", crop.Width, crop.Height)
		}
	case BrowseAction:
		if action.Browse.URL == "" || action.Browse.Width <= 0 || action.Browse.Height <= 0 {
			return "browse needs url, and width and height above 0"
		}
	case LogAction:
		return logProblem(*action.Log)
	case ConsoleAction:
		if action.Console.User == "" {
			return "console has no user"
		}
	case OpenAction:
		if action.Open.URL == "" {
			return "open has no url"
		}
	}
	return ""
}

func controlProblem(control Control) string {
	if control.Window == "" {
		return "the control has no window"
	}
	if (control.ID == "") == (control.Name == "") {
		return fmt.Sprintf("the control in window %q sets id %q and name %q, set exactly one", control.Window, control.ID, control.Name)
	}
	return ""
}

func logProblem(excerpt LogExcerpt) string {
	if excerpt.File == "" || excerpt.Name == "" || excerpt.Match == "" {
		return "log needs file, name and match"
	}
	for _, pattern := range []string{excerpt.Match, excerpt.OK, excerpt.Failed} {
		if _, err := regexp.Compile(pattern); err != nil {
			return fmt.Sprintf("log pattern %q: %v", pattern, err)
		}
	}
	return ""
}
