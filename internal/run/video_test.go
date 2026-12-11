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
	require.True(t, strings.HasSuffix(filterGraph, "[part0][part1]concat=n=2:v=1:a=0[video]"), filterGraph)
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
	t.Run("recordedStepShowsEachPageItOpens", func(t *testing.T) {
		recordedStepShowsEachPageItOpens(t, ffmpegPath)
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
	// Each click and each passed shot holds a second, and the commands' seconds add nothing.
	length := videoLength(t, ffmpegPath, filepath.Join(outDir, gotStory.Video))
	require.InDelta(t, 4.0, length.Seconds(), 0.5)
	require.NoDirExists(t, filepath.Join(outDir, "recordings"))
}

func recordedStepShowsEachPageItOpens(t *testing.T, ffmpegPath string) {
	storyPath := writeStory(t, `{web: [%[1]s, driver, 'http://hello.test/']}`, `steps:
  - driver: web
    do:
      - click: {window: Home, id: start}
      - open: {url: 'http://hello.test/'}
      - shot: {window: Dashboard}
    caption: Sam opens the dashboard.
`)
	outDir := filepath.Join(filepath.Dir(storyPath), "out")

	err := RunWithVideo(storyPath, outDir, ffmpegPath)
	require.NoError(t, err)

	// The click's second comes from the first page's recording, which ends before the opened page's recording starts.
	length := videoLength(t, ffmpegPath, filepath.Join(outDir, "story.webm"))
	require.InDelta(t, 3.0, length.Seconds(), 0.5)
}

func videoLength(t *testing.T, ffmpegPath string, file string) time.Duration {
	t.Helper()
	probedDuration := regexp.MustCompile(`Duration: (\d+):(\d+):(\d+\.\d+)`)
	// ffmpeg exits 1 after printing the input's details, since the probe names no output file.
	output, _ := exec.Command(ffmpegPath, "-hide_banner", "-i", file).CombinedOutput()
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
	storyRunner := &runner{}
	pageDriver := &Driver{video: &Recording{File: "page.webm"}, videoRequestID: 1, nextID: 1}
	stepStarted := time.Now()

	clicked := storyRunner.addVideoPart(pageDriver, 0, stepStarted)
	pageDriver.videoRequestID, pageDriver.nextID = 2, 2
	shot := storyRunner.addVideoPart(pageDriver, 1, clicked)

	require.Equal(t, []videoPart{{Recording: Recording{File: "page.webm"}, From: stepStarted, To: shot}},
		storyRunner.videoParts)
}
