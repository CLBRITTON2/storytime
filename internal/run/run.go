package run

import (
	"bytes"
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
	drivers   map[string]*Driver
	// actedStep is the number of the last step that did more than read a log, and logStarts the size of each log file
	// the story reads when that step started: a step that only reads a log shows what that step wrote to it.
	actedStep int
	logStarts map[string]int64
	// ffmpegPath is the ffmpeg program of a recorded run, empty when the run records nothing.
	ffmpegPath string
	videoParts []videoPart
}

// actionsHeld are the actions a recorded run holds for actionHold after.
var actionsHeld = []story.ActionName{story.ClickAction, story.TypeAction, story.PickAction, story.OpenAction,
	story.DownloadAction, story.LaunchAction}

// Run runs the story file. Teardown runs even when a step fails, and manifest.yaml is written only when every step
// passed.
func Run(storyPath string, outDir string) error {
	return runAndWriteManifest(storyPath, outDir, "")
}

// RunWithVideo runs the story file as Run does while its drivers record, and joins the parts of their recordings that
// show each driver action into <outDir>/<anchor>.webm with the ffmpeg program at ffmpegPath. A command or log adds
// nothing.
func RunWithVideo(storyPath string, outDir string, ffmpegPath string) error {
	return runAndWriteManifest(storyPath, outDir, ffmpegPath)
}

func runAndWriteManifest(storyPath string, outDir string, ffmpegPath string) error {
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
		storyPath:  storyPath,
		storyDir:   filepath.Dir(absoluteStoryPath),
		outDir:     absoluteOutDir,
		runStory:   runStory,
		runLog:     runLog,
		drivers:    map[string]*Driver{},
		ffmpegPath: ffmpegPath,
	}
	if ffmpegPath != "" {
		if err := os.MkdirAll(storyRunner.recordingsDir(), 0o755); err != nil {
			return err
		}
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
	if len(storyRunner.videoParts) > 0 {
		manifest.Video = manifest.Anchor + ".webm"
		if err := joinVideoParts(ffmpegPath, storyRunner.videoParts, filepath.Join(outDir, manifest.Video)); err != nil {
			return err
		}
		if err := os.RemoveAll(storyRunner.recordingsDir()); err != nil {
			return err
		}
	}
	var encoded bytes.Buffer
	encoder := yaml.NewEncoder(&encoded)
	// At the default indent of 4, yaml.v3 writes a command output that starts with a blank line or a space as a
	// block scalar it cannot read back.
	encoder.SetIndent(2)
	if err := encoder.Encode(manifest); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "manifest.yaml"), encoded.Bytes(), 0o644)
}

// runSetupAndSteps stops at the first setup command, driver start or step that fails.
func (r *runner) runSetupAndSteps() ([]story.Step, error) {
	for _, command := range r.runStory.Setup {
		if _, err := r.runShellCommand(command); err != nil {
			return nil, fmt.Errorf("%s: setup: %w", r.storyPath, err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.runStory.Drivers)) {
		commandLine := r.runStory.Drivers[name]
		if r.ffmpegPath != "" {
			commandLine = append(slices.Clone(commandLine), "--video", r.recordingsDir())
		}
		started, err := StartDriver(commandLine, r.storyDir, r.runLog)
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
		if err := started.Stop(); err != nil {
			stopErrs = append(stopErrs, fmt.Errorf("%s: driver %s: %w", r.storyPath, name, err))
		}
	}
	return errors.Join(stopErrs...)
}

// runStep runs the step's actions, then retakes its card from the last action until the card shows the step's
// expect text or 15 seconds pass. A command card runs once, since running it again repeats what it does.
func (r *runner) runStep(step story.RunStep, number int) (story.Step, error) {
	last := step.Do[len(step.Do)-1]
	onlyReadsLog := len(step.Do) == 1 && last.Log != nil
	if !onlyReadsLog || r.logStarts == nil {
		starts := map[string]int64{}
		for _, storyStep := range r.runStory.Steps {
			for _, action := range storyStep.Do {
				if action.Log == nil {
					continue
				}
				size, err := logSize(r.storyFile(action.Log.File))
				if err != nil {
					return story.Step{}, fmt.Errorf("log: %w", err)
				}
				starts[action.Log.File] = size
			}
		}
		r.actedStep, r.logStarts = number, starts
	}
	var logStart int64
	if last.Log != nil {
		logStart = r.logStarts[last.Log.File]
	}
	stepDriver := r.drivers[step.Driver]
	actionStarted := time.Now()
	for _, action := range step.Do[:len(step.Do)-1] {
		requestIDBefore := lastRequestID(stepDriver)
		if err := r.runAction(action, stepDriver); err != nil {
			return story.Step{}, fmt.Errorf("%s: %w", action.Name(), err)
		}
		actionStarted = r.addVideoPart(stepDriver, requestIDBefore, actionStarted)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		requestIDBefore := lastRequestID(stepDriver)
		card, shown, err := r.takeCard(last, number, logStart, stepDriver)
		if err != nil {
			return story.Step{}, fmt.Errorf("%s: %w", last.Name(), err)
		}
		actionStarted = r.addVideoPart(stepDriver, requestIDBefore, actionStarted)
		card.Caption = step.Caption
		card.Audience = step.Audience
		unmet := ""
		if last.Log != nil && len(card.Lines) == 0 {
			unmet = fmt.Sprintf("no line was written to %s since step %d started", last.Log.File, r.actedStep)
		} else if !strings.Contains(shown, step.Expect) {
			unmet = fmt.Sprintf("expect %q is not in what %s captured, which run.log shows", step.Expect, last.Name())
		}
		if unmet == "" {
			// A page can finish drawing only as the shot is taken (Grafana's panels), so its passed shot holds too.
			if r.ffmpegPath != "" && last.Shot != nil {
				time.Sleep(actionHold)
				r.addVideoPart(stepDriver, requestIDBefore, actionStarted)
			}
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
func (r *runner) runAction(action story.Action, stepDriver *Driver) error {
	var err error
	switch action.Name() {
	case story.ClickAction:
		_, err = CallDriver(stepDriver, action.Name(), *action.Click)
	case story.TypeAction:
		if action.Type.From == "" {
			_, err = CallDriver(stepDriver, action.Name(), *action.Type)
		} else {
			err = TypeFromCommand(stepDriver, *action.Type, r.runStory.Shell, r.storyDir, r.runLog)
		}
	case story.PickAction:
		_, err = CallDriver(stepDriver, action.Name(), *action.Pick)
	case story.ConsoleAction:
		_, err = CallDriver(stepDriver, action.Name(), *action.Console)
	case story.OpenAction:
		_, err = CallDriver(stepDriver, action.Name(), *action.Open)
	case story.DownloadAction:
		_, err = CallDriver(stepDriver, action.Name(), *action.Download)
	case story.LaunchAction:
		_, err = CallDriver(stepDriver, action.Name(), *action.Launch)
	case story.CommandAction:
		_, err = r.runShellCommand(action.Command)
	}
	heldForViewer := r.ffmpegPath != "" && slices.Contains(actionsHeld, action.Name())
	if err == nil && heldForViewer {
		time.Sleep(actionHold)
	}
	return err
}

// Each part shows one recording, since a web driver records each page it opens in a file of its own.
func (r *runner) addVideoPart(stepDriver *Driver, requestIDBefore int, actionStarted time.Time) time.Time {
	now := time.Now()
	if stepDriver == nil || stepDriver.videoRequestID <= requestIDBefore {
		return now
	}
	shown := videoPart{Recording: *stepDriver.video, From: actionStarted, To: now}
	last := len(r.videoParts) - 1
	extendsLast := last >= 0 && r.videoParts[last].Recording == shown.Recording && r.videoParts[last].To.Equal(shown.From)
	if extendsLast {
		r.videoParts[last].To = shown.To
	} else {
		r.videoParts = append(r.videoParts, shown)
	}
	return now
}

func lastRequestID(stepDriver *Driver) int {
	if stepDriver == nil {
		return 0
	}
	return stepDriver.nextID
}

// recordingsDir is where the drivers of a recorded run write their recordings, which the run deletes once it joined
// them.
func (r *runner) recordingsDir() string {
	return filepath.Join(r.outDir, "recordings")
}

func (r *runner) takeCard(action story.Action, number int, logStart int64, stepDriver *Driver) (story.Step, string, error) {
	shotPath := filepath.ToSlash(filepath.Join("shots", fmt.Sprintf("step-%02d.png", number)))
	switch action.Name() {
	case story.ShotAction:
		absoluteShotPath := filepath.Join(r.outDir, shotPath)
		reply, err := CallDriver(stepDriver, action.Name(), ShotRequest{WindowShot: *action.Shot, Path: absoluteShotPath})
		if err != nil {
			return story.Step{}, "", err
		}
		if !slices.Contains(reply.Files, absoluteShotPath) {
			return story.Step{}, "", fmt.Errorf("driver wrote %q, not the shot %q", reply.Files, absoluteShotPath)
		}
		if reply.URL != "" {
			return story.Step{Browser: shotPath, URL: reply.URL}, reply.Text, nil
		}
		return story.Step{Shot: shotPath, Window: action.Shot.Window}, reply.Text, nil
	case story.BrowseAction:
		pageText, err := visitPage(*action.Browse, filepath.Join(r.outDir, shotPath))
		return story.Step{Browser: shotPath, URL: action.Browse.URL}, pageText, err
	case story.LogAction:
		lines, err := ReadLogLines(*action.Log, r.storyFile(action.Log.File), logStart)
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

func (r *runner) runShellCommand(command string) (string, error) {
	return RunShellCommand(r.runStory.Shell, command, r.storyDir, r.runLog)
}

// RunShellCommand fails when command exits non-zero.
func RunShellCommand(shell []string, command string, dir string, runLog io.Writer) (string, error) {
	process := exec.Command(shell[0], append(shell[1:], command)...)
	process.Dir = dir
	// A command that starts the app leaves it holding the output pipe, so stop waiting for the pipe soon after the
	// command itself exits.
	process.WaitDelay = 2 * time.Second
	combined, err := process.CombinedOutput()
	output := strings.TrimRight(strings.ReplaceAll(string(combined), "\r\n", "\n"), "\n ")
	if _, logErr := fmt.Fprintf(runLog, "%s\n%s\n", command, output); logErr != nil {
		return output, logErr
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return output, fmt.Errorf("%q failed: %w: %s", command, err, output)
	}
	return output, nil
}

// TypeFromCommand runs typed.From with the window's text in STORYTIME_WINDOW_TEXT.
func TypeFromCommand(storyDriver *Driver, typed story.TypedText, shell []string, dir string, runLog io.Writer) error {
	reply, err := CallDriver(storyDriver, WindowTextAction, WindowTextRequest{Window: typed.Window})
	if err != nil {
		return fmt.Errorf("read the text of window %q: %w", typed.Window, err)
	}
	text, err := commandStdout(shell, typed.From, dir, reply.Text, runLog)
	if err != nil {
		return err
	}
	_, err = CallDriver(storyDriver, story.TypeAction, story.TypedText{Control: typed.Control, Text: text})
	return err
}

// commandStdout's stdout can be a password or a one-time code, so it reaches neither runLog nor an error.
func commandStdout(shell []string, command string, dir string, windowText string, runLog io.Writer) (string, error) {
	process := exec.Command(shell[0], append(shell[1:], command)...)
	process.Dir = dir
	process.Env = append(os.Environ(), "STORYTIME_WINDOW_TEXT="+windowText)
	process.WaitDelay = 2 * time.Second
	var stdout, stderr bytes.Buffer
	process.Stdout = &stdout
	process.Stderr = &stderr
	runErr := process.Run()
	text := strings.TrimSuffix(strings.TrimSuffix(stdout.String(), "\n"), "\r")
	errText := strings.TrimSpace(stderr.String())
	if _, logErr := fmt.Fprintf(runLog, "%s\n%s\n", command, errText); logErr != nil {
		return "", logErr
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return "", fmt.Errorf("%q exited %d: %s", command, exitErr.ExitCode(), errText)
	}
	if runErr != nil && !errors.Is(runErr, exec.ErrWaitDelay) {
		return "", fmt.Errorf("%q failed: %w: %s", command, runErr, errText)
	}
	if text == "" {
		return "", fmt.Errorf("%q exited 0 and printed nothing to type: %s", command, errText)
	}
	return text, nil
}

func (r *runner) storyFile(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(r.storyDir, path)
}
