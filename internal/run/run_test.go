package run

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/CLBRITTON2/storytime/internal/story"
)

// TestMain lets the test binary stand in for a story's shell and driver when STORYTIME_TEST_HELPER is set: its first
// argument says which. A driver's second argument, when given, is the URL of the page its shots show.
func TestMain(m *testing.M) {
	if os.Getenv("STORYTIME_TEST_HELPER") == "" {
		os.Exit(m.Run())
	}
	if os.Args[1] == "shell" {
		os.Exit(runFakeShell(os.Args[2]))
	}
	pageURL := ""
	if len(os.Args) > 2 {
		pageURL = os.Args[2]
	}
	os.Exit(runFakeDriver(pageURL))
}

// runFakeShell knows three commands: "echo <text>" prints text, "touch <file>" creates file and
// "append <file> <line>" adds line to file. Any other command fails.
func runFakeShell(command string) int {
	verb, operand, _ := strings.Cut(command, " ")
	switch verb {
	case "echo":
		fmt.Println(operand)
		return 0
	case "touch":
		if err := os.WriteFile(operand, nil, 0o644); err != nil {
			fmt.Println(err)
			return 1
		}
		return 0
	case "append":
		logPath, line, _ := strings.Cut(operand, " ")
		logFile, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Println(err)
			return 1
		}
		_, writeErr := logFile.WriteString(line + "\n")
		if err := errors.Join(writeErr, logFile.Close()); err != nil {
			fmt.Println(err)
			return 1
		}
		return 0
	default:
		fmt.Printf("unknown command %q\n", command)
		return 1
	}
}

// runFakeDriver fails a click on the control with id "missing" and a console move to the user "nobody", writes a
// shot's path and replies with the text "Hello from the window, shot <n>", where n counts the shots taken, and with
// pageURL, and succeeds at everything else.
func runFakeDriver(pageURL string) int {
	shotCount := 0
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request driverRequest
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		reply := driverReply{ID: request.ID, OK: true}
		switch request.Action {
		case story.ClickAction:
			var control story.Control
			if err := json.Unmarshal(request.Args, &control); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if control.ID == "missing" {
				reply = driverReply{ID: request.ID, Error: "no control with id missing"}
			}
		case story.ConsoleAction:
			var console story.ConsoleUser
			if err := json.Unmarshal(request.Args, &console); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if console.User == "nobody" {
				reply = driverReply{ID: request.ID, Error: "nobody has a Windows session"}
			}
		case story.ShotAction:
			var shot shotRequest
			if err := json.Unmarshal(request.Args, &shot); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if err := os.WriteFile(shot.Path, []byte("png"), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			shotCount++
			windowText := fmt.Sprintf("Hello from the window, shot %d", shotCount)
			reply = driverReply{ID: request.ID, OK: true, Files: []string{shot.Path}, Text: windowText, URL: pageURL}
		}
		encoded, err := json.Marshal(reply)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println(string(encoded))
	}
	return 0
}

func TestRun(t *testing.T) {
	t.Run("passingStoryWritesManifestThatRenderReads", passingStoryWritesManifestThatRenderReads)
	t.Run("failedStepRunsTeardown", failedStepRunsTeardown)
	t.Run("failedDriverActionNamesStepAndAction", failedDriverActionNamesStepAndAction)
	t.Run("logCardHoldsOnlyLinesWrittenDuringStep", logCardHoldsOnlyLinesWrittenDuringStep)
	t.Run("shotIsRetakenUntilExpectShows", shotIsRetakenUntilExpectShows)
	t.Run("replacedLogIsReadFromItsBeginning", replacedLogIsReadFromItsBeginning)
	t.Run("consoleActionSendsUserToDriver", consoleActionSendsUserToDriver)
	t.Run("stepShotGoesToItsNamedDriver", stepShotGoesToItsNamedDriver)
}

// writeStory writes a story whose shell and drivers are this test binary, with the given setup, teardown and steps.
// Each %[1]s in drivers, the YAML of the story's drivers map, becomes the test binary's path.
func writeStory(t *testing.T, drivers string, body string) string {
	t.Helper()
	t.Setenv("STORYTIME_TEST_HELPER", "1")
	testBinary, err := os.Executable()
	require.NoError(t, err)
	encodedBinary, err := json.Marshal(testBinary)
	require.NoError(t, err)
	storyPath := filepath.Join(t.TempDir(), "story.yaml")
	header := fmt.Sprintf("title: A story\nwho: Sam\nshell: [%[1]s, shell]\ndrivers: "+drivers+"\n", encodedBinary)
	err = os.WriteFile(storyPath, []byte(header+body), 0o644)
	require.NoError(t, err)
	return storyPath
}

func passingStoryWritesManifestThatRenderReads(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `setup: [echo ready]
steps:
  - do:
      - click: {window: App, id: start}
      - shot: {window: App}
    expect: Hello
    caption: Sam starts the app.
  - do:
      - command: echo done
    expect: done
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")
	pagePath := filepath.Join(filepath.Dir(storyPath), "page.yaml")
	err := os.WriteFile(pagePath, []byte("title: A page\nsummary: Summary.\ntested: Tested.\nstories: [out/manifest.yaml]\n"), 0o644)
	require.NoError(t, err)

	err = Run(storyPath, outDir)
	require.NoError(t, err)

	page, err := story.LoadPage(pagePath)
	require.NoError(t, err)
	gotSteps := page.Stories[0].Steps
	wantSteps := []story.Step{
		{Shot: filepath.Join(outDir, "shots", "step-01.png"), Caption: "Sam starts the app."},
		{Command: "echo done", Output: "done"},
	}
	require.Equal(t, wantSteps, gotSteps)
	gotAnchor := page.Stories[0].Anchor
	require.Equal(t, "story", gotAnchor)
}

func failedStepRunsTeardown(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `teardown: [touch torn-down]
steps:
  - do:
      - command: echo hello
    expect: goodbye
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)

	var stepErr *story.StepError
	require.ErrorAs(t, err, &stepErr)
	require.Equal(t, 1, stepErr.StepNumber)
	require.Contains(t, stepErr.Problem, `expect "goodbye"`)
	tornDownPath := filepath.Join(filepath.Dir(storyPath), "torn-down")
	_, statErr := os.Stat(tornDownPath)
	require.NoError(t, statErr)
}

func failedDriverActionNamesStepAndAction(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - click: {window: App, id: missing}
      - shot: {window: App}
    caption: Sam clicks a control that is not there.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)

	var stepErr *story.StepError
	require.ErrorAs(t, err, &stepErr)
	require.Equal(t, 1, stepErr.StepNumber)
	require.Equal(t, "click: driver: no control with id missing", stepErr.Problem)
}

func logCardHoldsOnlyLinesWrittenDuringStep(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `setup: [append app.log 09:59:59 ALLOWED before]
steps:
  - do:
      - command: append app.log 10:00:01 ALLOWED controller
      - command: append app.log 10:00:02 DENIED router
      - command: append app.log noise
      - log:
          file: app.log
          name: App log
          match: '(?P<time>\d\d:\d\d:\d\d) \w+ (?P<text>\w+)'
          ok: ALLOWED
          failed: DENIED
    expect: router
    caption: The log shows the app reaching the controller.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)
	require.NoError(t, err)

	manifest, err := os.ReadFile(filepath.Join(outDir, "manifest.yaml"))
	require.NoError(t, err)
	var gotStory story.Story
	err = yaml.Unmarshal(manifest, &gotStory)
	require.NoError(t, err)
	wantLines := []story.LogLine{
		{Time: "10:00:01", Text: "controller", Mark: story.MarkOK},
		{Time: "10:00:02", Text: "router", Mark: story.MarkFailed},
	}
	require.Equal(t, wantLines, gotStory.Steps[0].Lines)
}

func shotIsRetakenUntilExpectShows(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - shot: {window: App}
    expect: shot 3
    caption: The app shows its third frame.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)

	require.NoError(t, err)
}

func replacedLogIsReadFromItsBeginning(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `setup:
  - append app.log 09:59:58 ALLOWED a-long-line-from-before-the-step
  - append app.log 09:59:59 ALLOWED another-long-line-from-before-the-step
steps:
  - do:
      - command: touch app.log
      - command: append app.log 10:00:01 ALLOWED fresh
      - log:
          file: app.log
          name: App log
          match: '(?P<time>\d\d:\d\d:\d\d) \w+ (?P<text>\S+)'
    expect: fresh
    caption: The app starts a new log.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)
	require.NoError(t, err)

	manifest, err := os.ReadFile(filepath.Join(outDir, "manifest.yaml"))
	require.NoError(t, err)
	var gotStory story.Story
	err = yaml.Unmarshal(manifest, &gotStory)
	require.NoError(t, err)
	wantLines := []story.LogLine{{Time: "10:00:01", Text: "fresh"}}
	require.Equal(t, wantLines, gotStory.Steps[0].Lines)
}

func consoleActionSendsUserToDriver(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - console: {user: nobody}
      - shot: {window: App}
    caption: Nobody signs in.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)

	var stepErr *story.StepError
	require.ErrorAs(t, err, &stepErr)
	require.Equal(t, "console: driver: nobody has a Windows session", stepErr.Problem)
}

func stepShotGoesToItsNamedDriver(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver], web: [%[1]s, driver, 'http://hello.test/']}`, `steps:
  - driver: web
    do:
      - open: {url: 'http://hello.test/'}
      - shot: {window: Hello}
    caption: Sam opens the page.
  - driver: app
    do:
      - shot: {window: App}
    caption: Sam looks at the app.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)
	require.NoError(t, err)

	manifest, err := os.ReadFile(filepath.Join(outDir, "manifest.yaml"))
	require.NoError(t, err)
	var gotStory story.Story
	err = yaml.Unmarshal(manifest, &gotStory)
	require.NoError(t, err)
	wantSteps := []story.Step{
		{Browser: "shots/step-01.png", URL: "http://hello.test/", Caption: "Sam opens the page."},
		{Shot: "shots/step-02.png", Caption: "Sam looks at the app."},
	}
	require.Equal(t, wantSteps, gotStory.Steps)
}
