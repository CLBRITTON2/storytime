package run

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/CLBRITTON2/storytime/internal/story"
)

// TestMain lets the test binary stand in for a story's shell and driver when STORYTIME_TEST_HELPER is set: its first
// argument says which. A driver's next argument driver.ts, when given, makes the runner take it for a web driver. Its
// next argument, when given and not --video, is the URL of the page its shots show, and --video <folder> at the end is
// the one a recorded run appends.
func TestMain(m *testing.M) {
	if os.Getenv("STORYTIME_TEST_HELPER") == "" {
		os.Exit(m.Run())
	}
	if os.Args[1] == "shell" {
		os.Exit(runFakeShell(os.Args[2]))
	}
	driverArgs := os.Args[2:]
	videoFolder := ""
	if len(driverArgs) >= 2 && driverArgs[len(driverArgs)-2] == "--video" {
		videoFolder = driverArgs[len(driverArgs)-1]
		driverArgs = driverArgs[:len(driverArgs)-2]
	}
	if len(driverArgs) > 0 && driverArgs[0] == "driver.ts" {
		driverArgs = driverArgs[1:]
	}
	pageURL := ""
	if len(driverArgs) > 0 {
		pageURL = driverArgs[0]
	}
	os.Exit(runFakeDriver(pageURL, videoFolder))
}

// runFakeShell knows six commands: "echo <text>" prints text, "sleep <seconds>" waits, "touch <file>" creates file,
// "append <file> <line>" adds line to file, "window-text" prints STORYTIME_WINDOW_TEXT after "the window shows " and
// "fail" writes "no secret in the window" to stderr and exits 3. Any other command fails.
func runFakeShell(command string) int {
	verb, operand, _ := strings.Cut(command, " ")
	switch verb {
	case "echo":
		fmt.Println(operand)
		return 0
	case "sleep":
		seconds, err := strconv.Atoi(operand)
		if err != nil {
			fmt.Println(err)
			return 1
		}
		time.Sleep(time.Duration(seconds) * time.Second)
		return 0
	case "window-text":
		fmt.Println("the window shows " + os.Getenv("STORYTIME_WINDOW_TEXT"))
		return 0
	case "fail":
		fmt.Fprintln(os.Stderr, "no secret in the window")
		return 3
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

// runFakeDriver fails a click on the control with id "missing" and a console move to the user "nobody", writes the
// text "a token" to a download's path, writes what a type types to typed.txt, replies to window_text with "secret
// JBSWY3DP", writes a shot's path and replies with the text "Hello from the window, shot <n>", where n counts the shots
// taken, and with pageURL, and succeeds at everything else. A click on the control with id "enter" loads a page for
// 1.5 s, which window_text waits for and a shot shows as the text "Loading". An open takes 2 s and a front 1 s and adds a line to
// fronted.txt. Given a videoFolder, it first records ffmpeg's 10 s test pattern there and names it in every reply. Once
// its stdin closes it adds "driver stopped" to events.txt.
func runFakeDriver(pageURL string, videoFolder string) int {
	var recording *Recording
	if videoFolder != "" {
		started, err := recordTestPattern(filepath.Join(videoFolder, fmt.Sprintf("fake-%d.mkv", os.Getpid())))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		recording = started
	}
	shotCount := 0
	var pageLoaded time.Time
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request driverRequest
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		reply := DriverReply{ID: request.ID, OK: true}
		switch request.Action {
		case story.ClickAction:
			var control story.Control
			if err := json.Unmarshal(request.Args, &control); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if control.ID == "missing" {
				reply = DriverReply{ID: request.ID, Error: "no control with id missing"}
			}
			if control.ID == "enter" {
				pageLoaded = time.Now().Add(1500 * time.Millisecond)
			}
		case story.ConsoleAction:
			var console story.ConsoleUser
			if err := json.Unmarshal(request.Args, &console); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if console.User == "nobody" {
				reply = DriverReply{ID: request.ID, Error: "nobody has a Windows session"}
			}
		case story.DownloadAction:
			var download story.FileDownload
			if err := json.Unmarshal(request.Args, &download); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if err := os.WriteFile(download.Path, []byte("a token"), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			reply.Files = []string{download.Path}
		case story.TypeAction:
			var typed story.TypedText
			if err := json.Unmarshal(request.Args, &typed); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if err := os.WriteFile("typed.txt", []byte(typed.Text), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		case WindowTextAction:
			time.Sleep(time.Until(pageLoaded))
			reply.Text = "secret JBSWY3DP"
		case story.LaunchAction:
			var launch story.ProgramLaunch
			if err := json.Unmarshal(request.Args, &launch); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			launched := launch.Program + " " + strings.Join(launch.Arguments, " ")
			if err := os.WriteFile("launched.txt", []byte(launched), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		case story.OpenAction:
			time.Sleep(2 * time.Second)
		case FrontAction:
			time.Sleep(time.Second)
			fronted, err := os.OpenFile("fronted.txt", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			_, writeErr := fronted.WriteString("front\n")
			if err := errors.Join(writeErr, fronted.Close()); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		case story.ShotAction:
			var shot ShotRequest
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
			if time.Now().Before(pageLoaded) {
				windowText = "Loading"
			}
			reply = DriverReply{ID: request.ID, OK: true, Files: []string{shot.Path}, Text: windowText, URL: pageURL}
		}
		if reply.OK {
			reply.Video = recording
		}
		encoded, err := json.Marshal(reply)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println(string(encoded))
	}
	events, err := os.OpenFile("events.txt", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_, writeErr := events.WriteString("driver stopped\n")
	if err := errors.Join(writeErr, events.Close()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// recordTestPattern sets Start after the encode, as a real driver's recording starts before it reads a request.
func recordTestPattern(file string) (*Recording, error) {
	ffmpegOutput, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi",
		"-i", "testsrc=size=320x240:rate=25:duration=10", "-y", file).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("record the test pattern to %s: %w: %s", file, err, ffmpegOutput)
	}
	return &Recording{File: file, Start: time.Now().UnixMilli()}, nil
}

func TestRun(t *testing.T) {
	t.Run("passingStoryWritesManifestThatRenderReads", passingStoryWritesManifestThatRenderReads)
	t.Run("failedStepRunsTeardown", failedStepRunsTeardown)
	t.Run("failedDriverActionNamesStepAndAction", failedDriverActionNamesStepAndAction)
	t.Run("logCardHoldsEveryLineWrittenDuringStep", logCardHoldsEveryLineWrittenDuringStep)
	t.Run("stepThatOnlyReadsLogHoldsLinesOfTheStepBefore", stepThatOnlyReadsLogHoldsLinesOfTheStepBefore)
	t.Run("shotIsRetakenUntilExpectShows", shotIsRetakenUntilExpectShows)
	t.Run("replacedLogIsReadFromItsBeginning", replacedLogIsReadFromItsBeginning)
	t.Run("tableCommandOutputSurvivesTheManifest", tableCommandOutputSurvivesTheManifest)
	t.Run("consoleActionSendsUserToDriver", consoleActionSendsUserToDriver)
	t.Run("downloadActionSavesToItsPathInTheStoryFolder", downloadActionSavesToItsPathInTheStoryFolder)
	t.Run("launchActionSendsItsProgramAndArgumentsToTheDriver", launchActionSendsItsProgramAndArgumentsToTheDriver)
	t.Run("stepShotGoesToItsNamedDriver", stepShotGoesToItsNamedDriver)
	t.Run("typeFromTypesOutputOfCommandThatSawWindowText", typeFromTypesOutputOfCommandThatSawWindowText)
	t.Run("typeFromCommandExitingNonZeroFailsWithExitCodeAndStderr", typeFromCommandExitingNonZeroFailsWithExitCodeAndStderr)
	t.Run("typeFromCommandPrintingNothingFailsStep", typeFromCommandPrintingNothingFailsStep)
	t.Run("driverStopsBeforeTeardown", driverStopsBeforeTeardown)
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
		{Shot: filepath.Join(outDir, "shots", "step-01.png"), Window: "App", Caption: "Sam starts the app."},
		{Command: "echo done", Output: "done"},
	}
	require.Equal(t, wantSteps, gotSteps)
	gotAnchor := page.Stories[0].Anchor
	require.Equal(t, "story", gotAnchor)
}

func driverStopsBeforeTeardown(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `teardown: [append events.txt teardown]
steps:
  - do:
      - click: {window: App, id: start}
      - shot: {window: App}
    expect: Hello
    caption: Sam starts the app.
`)

	err := Run(storyPath, filepath.Join(filepath.Dir(storyPath), "out"))
	require.NoError(t, err)

	events, err := os.ReadFile(filepath.Join(filepath.Dir(storyPath), "events.txt"))
	require.NoError(t, err)
	require.Equal(t, "driver stopped\nteardown\n", string(events))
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

func logCardHoldsEveryLineWrittenDuringStep(t *testing.T) {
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
		{Text: "noise"},
	}
	require.Equal(t, wantLines, gotStory.Steps[0].Lines)
}

func stepThatOnlyReadsLogHoldsLinesOfTheStepBefore(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `setup: [append app.log 09:59:59 ALLOWED before]
steps:
  - do:
      - command: append app.log 10:00:01 ALLOWED saved
      - shot: {window: App}
    caption: Sam saves.
  - do:
      - log:
          file: app.log
          name: App log
          match: '(?P<time>\d\d:\d\d:\d\d) \w+ (?P<text>\w+)'
    caption: The app logs the save.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)
	require.NoError(t, err)

	manifest, err := os.ReadFile(filepath.Join(outDir, "manifest.yaml"))
	require.NoError(t, err)
	var gotStory story.Story
	err = yaml.Unmarshal(manifest, &gotStory)
	require.NoError(t, err)
	require.Equal(t, []story.LogLine{{Time: "10:00:01", Text: "saved"}}, gotStory.Steps[1].Lines)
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

// The output stands for a Format-Table output, which starts with a blank line.
func tableCommandOutputSurvivesTheManifest(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - command: "echo \nName\n----"
    expect: Name
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)
	require.NoError(t, err)

	manifest, err := os.ReadFile(filepath.Join(outDir, "manifest.yaml"))
	require.NoError(t, err)
	var gotStory story.Story
	err = yaml.Unmarshal(manifest, &gotStory)
	require.NoError(t, err)
	require.Equal(t, "\nName\n----", gotStory.Steps[0].Output)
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

func downloadActionSavesToItsPathInTheStoryFolder(t *testing.T) {
	storyPath := writeStory(t, `{web: [%[1]s, driver]}`, `steps:
  - do:
      - download: {window: Hello, name: Get the token, path: token.jwt}
      - shot: {window: Hello}
    caption: Sam downloads the token.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)
	require.NoError(t, err)

	token, err := os.ReadFile(filepath.Join(filepath.Dir(storyPath), "token.jwt"))
	require.NoError(t, err)
	require.Equal(t, "a token", string(token))
}

func launchActionSendsItsProgramAndArgumentsToTheDriver(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - launch: {program: notepad.exe, arguments: [list.txt]}
      - shot: {window: Notepad}
    caption: Sam opens the list.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)
	require.NoError(t, err)

	launched, err := os.ReadFile(filepath.Join(filepath.Dir(storyPath), "launched.txt"))
	require.NoError(t, err)
	require.Equal(t, "notepad.exe list.txt", string(launched))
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
		{Shot: "shots/step-02.png", Window: "App", Caption: "Sam looks at the app."},
	}
	require.Equal(t, wantSteps, gotStory.Steps)
}

func typeFromTypesOutputOfCommandThatSawWindowText(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - type: {window: App, id: code, from: window-text}
      - shot: {window: App}
    caption: Sam types the code.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)
	require.NoError(t, err)

	typed, err := os.ReadFile(filepath.Join(filepath.Dir(storyPath), "typed.txt"))
	require.NoError(t, err)
	require.Equal(t, "the window shows secret JBSWY3DP", string(typed))
	runLog, err := os.ReadFile(filepath.Join(outDir, "run.log"))
	require.NoError(t, err)
	require.Contains(t, string(runLog), "window-text")
	require.NotContains(t, string(runLog), "the window shows")
}

func typeFromCommandExitingNonZeroFailsWithExitCodeAndStderr(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - type: {window: App, id: code, from: fail}
      - shot: {window: App}
    caption: Sam types the code.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)

	var stepErr *story.StepError
	require.ErrorAs(t, err, &stepErr)
	require.Equal(t, 1, stepErr.StepNumber)
	require.Equal(t, `type: "fail" exited 3: no secret in the window`, stepErr.Problem)
	_, statErr := os.Stat(filepath.Join(filepath.Dir(storyPath), "typed.txt"))
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func typeFromCommandPrintingNothingFailsStep(t *testing.T) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - type: {window: App, id: code, from: echo}
      - shot: {window: App}
    caption: Sam types the code.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := Run(storyPath, outDir)

	var stepErr *story.StepError
	require.ErrorAs(t, err, &stepErr)
	require.Contains(t, stepErr.Problem, `"echo" exited 0 and printed nothing to type`)
}
