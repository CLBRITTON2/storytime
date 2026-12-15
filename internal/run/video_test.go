package run

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/CLBRITTON2/storytime/internal/story"
)

func TestJoinArgumentsCutEachPartFromItsRecordingsStart(t *testing.T) {
	recordingStart := time.UnixMilli(1_797_002_975_000)
	parts := []videoPart{
		{Recording: Recording{File: "web.webm", Start: recordingStart.UnixMilli()},
			From: recordingStart.Add(1500 * time.Millisecond), To: recordingStart.Add(4 * time.Second)},
		{Recording: Recording{File: "screen.mkv", Start: recordingStart.UnixMilli()},
			From: recordingStart.Add(-time.Second), To: recordingStart.Add(2 * time.Second)},
	}

	arguments := joinArguments(parts, frameSize{Width: 1280, Height: 800}, "story.webm")

	require.Equal(t, []string{"-ss", "1.500", "-t", "2.500", "-i", "web.webm"}, arguments[3:9])
	require.Equal(t, []string{"-ss", "0.000", "-t", "2.000", "-i", "screen.mkv"}, arguments[9:15])
	filterGraph := arguments[16]
	require.True(t, strings.HasSuffix(filterGraph, "[part0][part1]concat=n=2:v=1:a=0,tpad=stop_mode=clone:stop_duration=2[video]"), filterGraph)
	require.Equal(t, "story.webm", arguments[len(arguments)-1])
}

func TestRunWithVideo(t *testing.T) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not on the PATH")
	}
	t.Run("recordedRunJoinsTheDriverStepsIntoOneVideo", func(t *testing.T) {
		recordedRunJoinsTheDriverStepsIntoOneVideo(t, ffmpegPath)
	})
	t.Run("recordedRunPutsTheActingWebDriverInFrontOnEachSwitch", func(t *testing.T) {
		recordedRunPutsTheActingWebDriverInFrontOnEachSwitch(t, ffmpegPath)
	})
	t.Run("recordedRunLeavesOutUseWithVideoFalse", func(t *testing.T) {
		recordedRunLeavesOutUseWithVideoFalse(t, ffmpegPath)
	})
	t.Run("recordedRunCutsThePageLoadAfterUseWithVideoFalse", func(t *testing.T) {
		recordedRunCutsThePageLoadAfterUseWithVideoFalse(t, ffmpegPath)
	})
	t.Run("recordedRunCutsTheWaitForAnOpenedPage", func(t *testing.T) {
		recordedRunCutsTheWaitForAnOpenedPage(t, ffmpegPath)
	})
}

func recordedRunJoinsTheDriverStepsIntoOneVideo(t *testing.T, ffmpegPath string) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - click: {window: App, id: start}
      - shot: {window: App}
    caption: Sam starts the app.
  - do:
      - command: sleep 1
  - do:
      - click: {window: App, id: next}
      - command: sleep 1
      - shot: {window: App}
    caption: Sam goes on.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := RunWithVideo(storyPath, outDir, ffmpegPath)
	require.NoError(t, err)

	manifest, err := os.ReadFile(filepath.Join(outDir, "manifest.yaml"))
	require.NoError(t, err)
	var gotStory story.Story
	err = yaml.Unmarshal(manifest, &gotStory)
	require.NoError(t, err)
	require.Equal(t, "story.webm", gotStory.Video)
	// Each click and each passed shot holds a second, the last frame 2 s, and the commands' seconds add nothing. The
	// runner's own time between the actions shows too, and grows on a loaded machine.
	length := videoLength(t, ffmpegPath, filepath.Join(outDir, gotStory.Video))
	require.InDelta(t, 6.0, length.Seconds(), 0.9)
	require.NoDirExists(t, filepath.Join(outDir, "recordings"))
}

func recordedRunPutsTheActingWebDriverInFrontOnEachSwitch(t *testing.T, ffmpegPath string) {
	shown, err := inConsoleSession()
	require.NoError(t, err)
	if !shown {
		t.Skip("a recorded run of a web driver runs only in the session shown on the screen")
	}
	storyPath := writeStory(t, `{alex: [%[1]s, driver, driver.ts], maya: [%[1]s, driver, driver.ts]}`, `steps:
  - driver: alex
    do:
      - shot: {window: App}
    caption: Alex opens the app.
  - driver: alex
    do:
      - shot: {window: App}
    caption: Alex goes on.
  - driver: maya
    do:
      - shot: {window: App}
    caption: Maya opens the app.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err = RunWithVideo(storyPath, outDir, ffmpegPath)
	require.NoError(t, err)

	fronted, err := os.ReadFile(filepath.Join(filepath.Dir(storyPath), "fronted.txt"))
	require.NoError(t, err)
	require.Equal(t, "front\nfront\n", string(fronted))
	// Each passed shot holds a second, the last frame 2 s, and the fronts' seconds add nothing.
	length := videoLength(t, ffmpegPath, filepath.Join(outDir, "story.webm"))
	require.InDelta(t, 5.0, length.Seconds(), 0.5)
}

func recordedRunLeavesOutUseWithVideoFalse(t *testing.T, ffmpegPath string) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `actions: actions.yaml
steps:
  - do:
      - use: {name: sign-in, video: false}
      - shot: {window: App}
    caption: Sam signs in.
`)
	actions := "sign-in:\n  - click: {window: App, id: sign-in}\n  - command: sleep 1\n  - click: {window: App, id: go}\n"
	err := os.WriteFile(filepath.Join(filepath.Dir(storyPath), "actions.yaml"), []byte(actions), 0o644)
	require.NoError(t, err)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err = RunWithVideo(storyPath, outDir, ffmpegPath)
	require.NoError(t, err)

	// Only the passed shot's second and the last frame's 2 s show: the clicks are left out, and left out actions are
	// not held.
	length := videoLength(t, ffmpegPath, filepath.Join(outDir, "story.webm"))
	require.InDelta(t, 3.0, length.Seconds(), 0.5)
}

func recordedRunCutsThePageLoadAfterUseWithVideoFalse(t *testing.T, ffmpegPath string) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `actions: actions.yaml
steps:
  - do:
      - use: {name: sign-in, video: false}
      - shot: {window: App}
    expect: Hello
    caption: Sam signs in.
`)
	actions := "sign-in:\n  - click: {window: App, id: enter}\n"
	err := os.WriteFile(filepath.Join(filepath.Dir(storyPath), "actions.yaml"), []byte(actions), 0o644)
	require.NoError(t, err)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err = RunWithVideo(storyPath, outDir, ffmpegPath)
	require.NoError(t, err)

	// The 1.5 s the page loads after the sign-in's click is cut, so only the passed shot's second and the last frame's
	// 2 s show.
	length := videoLength(t, ffmpegPath, filepath.Join(outDir, "story.webm"))
	require.InDelta(t, 3.0, length.Seconds(), 0.5)
}

func recordedRunCutsTheWaitForAnOpenedPage(t *testing.T, ffmpegPath string) {
	storyPath := writeStory(t, `{app: [%[1]s, driver]}`, `steps:
  - do:
      - open: {url: 'http://hello.test/'}
      - shot: {window: App}
    caption: Sam opens the app.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := RunWithVideo(storyPath, outDir, ffmpegPath)
	require.NoError(t, err)

	// The open's 2 s are cut, so its hold, the passed shot's and the last frame's 2 s show.
	length := videoLength(t, ffmpegPath, filepath.Join(outDir, "story.webm"))
	require.InDelta(t, 4.0, length.Seconds(), 0.5)
}

func videoLength(t *testing.T, ffmpegPath string, file string) time.Duration {
	t.Helper()
	probedDuration := regexp.MustCompile(`Duration: (\d+):(\d+):(\d+\.\d+)`)
	// ffmpeg exits 1 after printing the input's details, since the probe names no output file.
	output, err := exec.Command(ffmpegPath, "-hide_banner", "-i", file).CombinedOutput()
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr, string(output))
	match := probedDuration.FindStringSubmatch(string(output))
	require.NotNil(t, match, string(output))
	hours, err := strconv.Atoi(match[1])
	require.NoError(t, err)
	minutes, err := strconv.Atoi(match[2])
	require.NoError(t, err)
	seconds, err := strconv.ParseFloat(match[3], 64)
	require.NoError(t, err)
	return time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute + time.Duration(seconds*float64(time.Second))
}

func TestAddVideoPartExtendsThePartOfTheSameRecording(t *testing.T) {
	stepStarted := time.Now()
	storyRunner := &runner{videoFrom: stepStarted}
	pageDriver := &Driver{video: &Recording{File: "page.mkv"}, videoRequestID: 1, nextID: 1}
	click := story.Action{Click: &story.Control{Window: "App", Name: "Go"}}

	storyRunner.addVideoPart(click, pageDriver, 0)
	pageDriver.videoRequestID, pageDriver.nextID = 2, 2
	storyRunner.addVideoPart(click, pageDriver, 1)

	require.Equal(t, []videoPart{{Recording: Recording{File: "page.mkv"}, From: stepStarted, To: storyRunner.videoFrom}},
		storyRunner.videoParts)
}

func TestRunWithVideoOfWebDriverOutsideConsoleSessionFailsBeforeSetup(t *testing.T) {
	shown, err := inConsoleSession()
	require.NoError(t, err)
	if shown {
		t.Skip("the test runs in the console session, which -video records")
	}
	storyPath := writeStory(t, `{web: [node, ../drivers/web/driver.ts]}`, `setup:
  - touch setup-ran
steps:
  - driver: web
    do:
      - shot: {window: Home}
    caption: Sam opens the page.
`)

	err = RunWithVideo(storyPath, filepath.Join(filepath.Dir(storyPath), "out"), "ffmpeg")

	require.EqualError(t, err, "-video records the screen, so run storytime in the session shown on the screen")
	require.NoFileExists(t, filepath.Join(filepath.Dir(storyPath), "setup-ran"))
}
