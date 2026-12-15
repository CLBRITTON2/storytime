package run

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Recording is a video a driver records, named in its reply to each action it ran while recording.
type Recording struct {
	File string `json:"file"`
	// Start is when the file's first frame was taken, in milliseconds since the Unix epoch.
	Start int64 `json:"start"`
}

// videoPart is a stretch of the run to be cut out of the recording that shows it.
type videoPart struct {
	Recording Recording
	From      time.Time
	To        time.Time
}

type frameSize struct {
	Width  int
	Height int
}

// actionHold is how long a recorded run waits after each action that changes what the screen shows, so a viewer sees
// each result.
const actionHold = time.Second

var videoStreamSize = regexp.MustCompile(`Stream #\d+:\d+.*: Video: .*?, (\d+)x(\d+)`)

// joinVideoParts cuts each part out of its recording and joins them in order into outPath, a VP9 webm the size of the
// first part's recording. It holds its last frame for 2 s, so the story's end state shows longer than an action's
// result. A part from a recording of another size is scaled to fit and padded with black.
func joinVideoParts(ffmpegPath string, parts []videoPart, outPath string) error {
	size, err := recordingFrameSize(ffmpegPath, parts[0].Recording.File)
	if err != nil {
		return err
	}
	joining := exec.Command(ffmpegPath, joinArguments(parts, size, outPath)...)
	output, err := joining.CombinedOutput()
	if err != nil {
		return fmt.Errorf("join %d recorded steps into %s: %q failed: %w: %s", len(parts), outPath, joining.Args, err, output)
	}
	return nil
}

// recordingFrameSize reads the size of the file's video stream from what ffmpeg prints about its input. The size is
// rounded down to even numbers, which VP9's 4:2:0 frames need.
func recordingFrameSize(ffmpegPath string, file string) (frameSize, error) {
	// With no output file ffmpeg exits 1 after describing its input, so only the description counts.
	probing := exec.Command(ffmpegPath, "-hide_banner", "-i", file)
	output, err := probing.CombinedOutput()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return frameSize{}, fmt.Errorf("read the size of %s: %w", file, err)
	}
	match := videoStreamSize.FindSubmatch(output)
	if match == nil {
		return frameSize{}, fmt.Errorf("ffmpeg names no video stream size in %s: %s", file, output)
	}
	width, err := strconv.Atoi(string(match[1]))
	if err != nil {
		return frameSize{}, err
	}
	height, err := strconv.Atoi(string(match[2]))
	if err != nil {
		return frameSize{}, err
	}
	return frameSize{Width: width / 2 * 2, Height: height / 2 * 2}, nil
}

// joinArguments are ffmpeg's arguments for joinVideoParts. A part that starts before its recording does starts at
// the recording's first frame.
func joinArguments(parts []videoPart, size frameSize, outPath string) []string {
	arguments := []string{"-hide_banner", "-loglevel", "error"}
	var filters []string
	var joined strings.Builder
	for index, part := range parts {
		recordingStart := time.UnixMilli(part.Recording.Start)
		from := part.From
		if from.Before(recordingStart) {
			from = recordingStart
		}
		offset := from.Sub(recordingStart)
		length := part.To.Sub(from)
		arguments = append(arguments, "-ss", seconds(offset), "-t", seconds(length), "-i", part.Recording.File)
		filters = append(filters, fmt.Sprintf(
			"[%d:v]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=30,format=yuv420p[part%d]",
			index, size.Width, size.Height, size.Width, size.Height, index))
		fmt.Fprintf(&joined, "[part%d]", index)
	}
	filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=0,tpad=stop_mode=clone:stop_duration=2[video]",
		joined.String(), len(parts)))
	return append(arguments, "-filter_complex", strings.Join(filters, ";"), "-map", "[video]", "-an",
		"-c:v", "libvpx-vp9", "-crf", "24", "-b:v", "0", "-deadline", "good", "-cpu-used", "4", "-row-mt", "1",
		"-y", outPath)
}

func seconds(duration time.Duration) string {
	return strconv.FormatFloat(duration.Seconds(), 'f', 3, 64)
}
