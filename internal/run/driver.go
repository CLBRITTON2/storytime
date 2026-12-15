package run

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/CLBRITTON2/storytime/internal/story"
)

type driverRequest struct {
	ID     int              `json:"id"`
	Action story.ActionName `json:"action"`
	Args   json.RawMessage  `json:"args"`
}

type DriverReply struct {
	ID    int      `json:"id"`
	OK    bool     `json:"ok"`
	Error string   `json:"error"`
	Files []string `json:"files"`
	// Text is the window's text after a shot, which a step's expect is checked against.
	Text string `json:"text"`
	// URL is set by a driver whose shot is of a web page, and makes the shot a browser card.
	URL string `json:"url"`
	// Video is the recording that shows the action, set by a driver started with --video.
	Video *Recording `json:"video"`
}

// ShotRequest is a shot's arguments plus Path, the file the driver writes the PNG to.
type ShotRequest struct {
	story.WindowShot
	Path string `json:"path"`
}

// ControlFilter lists the controls on screen in Window whose name holds Name and whose kind is Kind: a UI Automation
// control type for the Windows driver, a role for the web driver. A driver refuses a filter with neither.
type ControlFilter struct {
	Window string `json:"window"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
}

// ControlsAction asks a driver for the controls a ControlFilter picks, one per line in the reply's text. It is a
// request of the explore tools only, never a story action.
const ControlsAction story.ActionName = "controls"

// CloseOpenedWindowsAction asks a Windows driver to close the windows opened since it started, and to name each one in
// the reply's text. The explore tools send it before stopping a Windows driver; it is never a story action.
const CloseOpenedWindowsAction story.ActionName = "close_opened_windows"

// WindowTextAction asks a driver for the text of a window, the text a shot's reply holds, with no shot. It is never a
// story action: a type with from sends it.
const WindowTextAction story.ActionName = "window_text"

// FrontAction asks a web driver that records to put its window in front of the other drivers' windows. A recorded run
// sends it before a step of a web driver whose window is not in front; it is never a story action.
const FrontAction story.ActionName = "front"

type WindowTextRequest struct {
	Window string `json:"window"`
}

type NoArgs struct{}

type DriverArgs interface {
	story.Control | story.TypedText | story.PickedItem | story.ConsoleUser | story.PageOpen | story.FileDownload |
		story.ProgramLaunch | ShotRequest | ControlFilter | WindowTextRequest | NoArgs
}

// Driver is a driver program speaking one JSON object per line on its stdin and stdout.
type Driver struct {
	process *exec.Cmd
	stdin   io.WriteCloser
	replies chan DriverReply
	// readErr holds why the reply stream ended, once replies is closed.
	readErr error
	nextID  int
	// video is the recording the last reply that named one named, and videoRequestID that reply's request id.
	video          *Recording
	videoRequestID int
}

const driverReplyTimeout = 60 * time.Second

const driverExitTimeout = 10 * time.Second

func StartDriver(commandLine []string, dir string, stderr io.Writer) (*Driver, error) {
	process := exec.Command(commandLine[0], commandLine[1:]...)
	process.Dir = dir
	process.Stderr = stderr
	stdin, err := process.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := process.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := process.Start(); err != nil {
		return nil, fmt.Errorf("start driver %q: %w", commandLine, err)
	}
	started := &Driver{process: process, stdin: stdin, replies: make(chan DriverReply)}
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			var reply DriverReply
			if err := json.Unmarshal(scanner.Bytes(), &reply); err != nil {
				started.readErr = fmt.Errorf("driver wrote a line that is not a JSON reply: %q: %w", scanner.Text(), err)
				close(started.replies)
				return
			}
			started.replies <- reply
		}
		started.readErr = fmt.Errorf("driver closed its stdout: %v", scanner.Err())
		close(started.replies)
	}()
	return started, nil
}

func CallDriver[Args DriverArgs](storyDriver *Driver, action story.ActionName, args Args) (DriverReply, error) {
	encodedArgs, err := json.Marshal(args)
	if err != nil {
		return DriverReply{}, err
	}
	storyDriver.nextID++
	request, err := json.Marshal(driverRequest{ID: storyDriver.nextID, Action: action, Args: encodedArgs})
	if err != nil {
		return DriverReply{}, err
	}
	if _, err := storyDriver.stdin.Write(append(request, '\n')); err != nil {
		return DriverReply{}, fmt.Errorf("send %s to the driver: %w", request, err)
	}
	select {
	case reply, open := <-storyDriver.replies:
		if !open {
			return DriverReply{}, storyDriver.readErr
		}
		if reply.ID != storyDriver.nextID {
			return DriverReply{}, fmt.Errorf("driver replied to request %d, want %d", reply.ID, storyDriver.nextID)
		}
		if !reply.OK {
			return DriverReply{}, fmt.Errorf("driver: %s", reply.Error)
		}
		if reply.Video != nil {
			storyDriver.video, storyDriver.videoRequestID = reply.Video, reply.ID
		}
		return reply, nil
	case <-time.After(driverReplyTimeout):
		return DriverReply{}, fmt.Errorf("driver sent no reply to %s within %s", request, driverReplyTimeout)
	}
}

// Stop closes the driver's stdin, which tells it to exit, and kills it when it has not exited in time.
func (d *Driver) Stop() error {
	if err := d.stdin.Close(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- d.process.Wait() }()
	select {
	case err := <-exited:
		if err != nil {
			return fmt.Errorf("driver exited: %w", err)
		}
		return nil
	case <-time.After(driverExitTimeout):
		if err := d.process.Process.Kill(); err != nil {
			return fmt.Errorf("kill the driver, which did not exit within %s of its stdin closing: %w", driverExitTimeout, err)
		}
		return fmt.Errorf("driver did not exit within %s of its stdin closing, so it was killed", driverExitTimeout)
	}
}
