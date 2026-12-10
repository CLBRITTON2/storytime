package run

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/CLBRITTON2/storytime/internal/story"
)

type runner struct {
	storyPath string
	storyDir  string
	outDir    string
	runStory  story.RunStory
	runLog    io.Writer
	drivers   map[string]*driver
}

// Run runs the story file. Teardown runs even when a step fails, and manifest.yaml is written only when every step
// passed.
func Run(storyPath string, outDir string) error {
	runStory, err := story.LoadRunStory(storyPath)
	if err != nil {
		return err
	}
	absoluteStoryPath, err := filepath.Abs(storyPath)
	if err != nil {
		return err
	}
	absoluteOutDir, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(outDir, "shots"), 0o755); err != nil {
		return err
	}
	runLog, err := os.Create(filepath.Join(outDir, "run.log"))
	if err != nil {
		return err
	}
	storyRunner := &runner{
		storyPath: storyPath,
		storyDir:  filepath.Dir(absoluteStoryPath),
		outDir:    absoluteOutDir,
		runStory:  runStory,
		runLog:    runLog,
		drivers:   map[string]*driver{},
	}
	steps, stepsErr := storyRunner.runSetupAndSteps()
	teardownErr := storyRunner.runTeardown()
	stopErr := storyRunner.stopDrivers()
	if err := errors.Join(stepsErr, teardownErr, stopErr, runLog.Close()); err != nil {
		return err
	}
	manifest := story.Story{
		Anchor: story.AnchorOf(storyPath),
		Title:  runStory.Title,
		Who:    runStory.Who,
		Steps:  steps,
		Under:  runStory.Under,
	}
	encoded, err := yaml.Marshal(manifest)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "manifest.yaml"), encoded, 0o644)
}

// runSetupAndSteps stops at the first setup command, driver start or step that fails.
func (r *runner) runSetupAndSteps() ([]story.Step, error) {
	for _, command := range r.runStory.Setup {
		if _, err := r.runShellCommand(command); err != nil {
			return nil, fmt.Errorf("%s: setup: %w", r.storyPath, err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.runStory.Drivers)) {
		started, err := startDriver(r.runStory.Drivers[name], r.storyDir, r.runLog)
		if err != nil {
			return nil, fmt.Errorf("%s: driver %s: %w", r.storyPath, name, err)
		}
		r.drivers[name] = started
	}
	var steps []story.Step
	var stepErr error
	for index, step := range r.runStory.Steps {
		card, err := r.runStep(step, index+1)
		if err != nil {
			stepErr = &story.StepError{StoryPath: r.storyPath, StepNumber: index + 1, Problem: err.Error()}
			break
		}
		steps = append(steps, card)
	}
	return steps, stepErr
}

// runTeardown runs every teardown command, even after one fails, and returns all their errors.
func (r *runner) runTeardown() error {
	var teardownErrs []error
	for _, command := range r.runStory.Teardown {
		if _, err := r.runShellCommand(command); err != nil {
			teardownErrs = append(teardownErrs, fmt.Errorf("%s: teardown: %w", r.storyPath, err))
		}
	}
	return errors.Join(teardownErrs...)
}

// stopDrivers stops every driver that started, even after one fails to stop, and returns all their errors.
func (r *runner) stopDrivers() error {
	var stopErrs []error
	for name, started := range r.drivers {
		if err := started.stop(); err != nil {
			stopErrs = append(stopErrs, fmt.Errorf("%s: driver %s: %w", r.storyPath, name, err))
		}
	}
	return errors.Join(stopErrs...)
}

// runStep runs the step's actions, then retakes its card from the last action until the card shows the step's
// expect text or 15 seconds pass. A command card runs once, since running it again repeats what it does.
func (r *runner) runStep(step story.RunStep, number int) (story.Step, error) {
	last := step.Do[len(step.Do)-1]
	var logStart int64
	if last.Log != nil {
		start, err := logSize(r.storyFile(last.Log.File))
		if err != nil {
			return story.Step{}, fmt.Errorf("log: %w", err)
		}
		logStart = start
	}
	stepDriver := r.drivers[step.Driver]
	for _, action := range step.Do[:len(step.Do)-1] {
		if err := r.runAction(action, stepDriver); err != nil {
			return story.Step{}, fmt.Errorf("%s: %w", action.Name(), err)
		}
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		card, shown, err := r.takeCard(last, number, logStart, stepDriver)
		if err != nil {
			return story.Step{}, fmt.Errorf("%s: %w", last.Name(), err)
		}
		card.Caption = step.Caption
		card.Audience = step.Audience
		unmet := ""
		if last.Log != nil && len(card.Lines) == 0 {
			unmet = fmt.Sprintf("no line of %s matching %q was written since the step started", last.Log.File, last.Log.Match)
		} else if !strings.Contains(shown, step.Expect) {
			unmet = fmt.Sprintf("expect %q is not in what %s captured, which run.log shows", step.Expect, last.Name())
		}
		if unmet == "" {
			return card, nil
		}
		if last.Name() == story.CommandAction || time.Now().After(deadline) {
			_, logErr := fmt.Fprintf(r.runLog, "step %d: %s captured:\n%s\n", number, last.Name(), shown)
			return story.Step{}, errors.Join(fmt.Errorf("%s: %s", last.Name(), unmet), logErr)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// runAction runs an action that comes before a step's last one.
func (r *runner) runAction(action story.Action, stepDriver *driver) error {
	var err error
	switch action.Name() {
	case story.ClickAction:
		_, err = callDriver(stepDriver, action.Name(), *action.Click)
	case story.TypeAction:
		_, err = callDriver(stepDriver, action.Name(), *action.Type)
	case story.PickAction:
		_, err = callDriver(stepDriver, action.Name(), *action.Pick)
	case story.ConsoleAction:
		_, err = callDriver(stepDriver, action.Name(), *action.Console)
	case story.OpenAction:
		_, err = callDriver(stepDriver, action.Name(), *action.Open)
	case story.CommandAction:
		_, err = r.runShellCommand(action.Command)
	}
	return err
}

func (r *runner) takeCard(action story.Action, number int, logStart int64, stepDriver *driver) (story.Step, string, error) {
	shotPath := filepath.ToSlash(filepath.Join("shots", fmt.Sprintf("step-%02d.png", number)))
	switch action.Name() {
	case story.ShotAction:
		absoluteShotPath := filepath.Join(r.outDir, shotPath)
		reply, err := callDriver(stepDriver, action.Name(), shotRequest{WindowShot: *action.Shot, Path: absoluteShotPath})
		if err != nil {
			return story.Step{}, "", err
		}
		if !slices.Contains(reply.Files, absoluteShotPath) {
			return story.Step{}, "", fmt.Errorf("driver wrote %q, not the shot %q", reply.Files, absoluteShotPath)
		}
		if reply.URL != "" {
			return story.Step{Browser: shotPath, URL: reply.URL}, reply.Text, nil
		}
		return story.Step{Shot: shotPath}, reply.Text, nil
	case story.BrowseAction:
		pageText, err := visitPage(*action.Browse, filepath.Join(r.outDir, shotPath))
		return story.Step{Browser: shotPath, URL: action.Browse.URL}, pageText, err
	case story.LogAction:
		lines, err := readLogLines(*action.Log, r.storyFile(action.Log.File), logStart)
		var texts []string
		for _, line := range lines {
			texts = append(texts, line.Text)
		}
		return story.Step{Log: action.Log.Name, Lines: lines}, strings.Join(texts, "\n"), err
	default:
		output, err := r.runShellCommand(action.Command)
		return story.Step{Command: action.Command, Output: output}, output, err
	}
}

// runShellCommand fails when command exits non-zero.
func (r *runner) runShellCommand(command string) (string, error) {
	shell := r.runStory.Shell
	process := exec.Command(shell[0], append(shell[1:], command)...)
	process.Dir = r.storyDir
	// A command that starts the app leaves it holding the output pipe, so stop waiting for the pipe soon after the
	// command itself exits.
	process.WaitDelay = 2 * time.Second
	combined, err := process.CombinedOutput()
	output := strings.TrimRight(strings.ReplaceAll(string(combined), "\r\n", "\n"), "\n ")
	if _, logErr := fmt.Fprintf(r.runLog, "%s\n%s\n", command, output); logErr != nil {
		return output, logErr
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return output, fmt.Errorf("%q failed: %w: %s", command, err, output)
	}
	return output, nil
}

func (r *runner) storyFile(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(r.storyDir, path)
}
