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

type driverReply struct {
	ID    int      `json:"id"`
	OK    bool     `json:"ok"`
	Error string   `json:"error"`
	Files []string `json:"files"`
	// Text is the window's text after a shot, which a step's expect is checked against.
	Text string `json:"text"`
	// URL is set by a driver whose shot is of a web page, and makes the shot a browser card.
	URL string `json:"url"`
}

// shotRequest is a shot's arguments plus Path, the file the driver writes the PNG to.
type shotRequest struct {
	story.WindowShot
	Path string `json:"path"`
}

type driverArgs interface {
	story.Control | story.TypedText | story.PickedItem | story.ConsoleUser | story.PageOpen | shotRequest
}

// driver is a driver program speaking one JSON object per line on its stdin and stdout.
type driver struct {
	process *exec.Cmd
	stdin   io.WriteCloser
	replies chan driverReply
	// readErr holds why the reply stream ended, once replies is closed.
	readErr error
	nextID  int
}

const driverReplyTimeout = 60 * time.Second

const driverExitTimeout = 10 * time.Second

func startDriver(commandLine []string, dir string, stderr io.Writer) (*driver, error) {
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
	started := &driver{process: process, stdin: stdin, replies: make(chan driverReply)}
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			var reply driverReply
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

func callDriver[Args driverArgs](storyDriver *driver, action story.ActionName, args Args) (driverReply, error) {
	encodedArgs, err := json.Marshal(args)
	if err != nil {
		return driverReply{}, err
	}
	storyDriver.nextID++
	request, err := json.Marshal(driverRequest{ID: storyDriver.nextID, Action: action, Args: encodedArgs})
	if err != nil {
		return driverReply{}, err
	}
	if _, err := storyDriver.stdin.Write(append(request, '\n')); err != nil {
		return driverReply{}, fmt.Errorf("send %s to the driver: %w", request, err)
	}
	select {
	case reply, open := <-storyDriver.replies:
		if !open {
			return driverReply{}, storyDriver.readErr
		}
		if reply.ID != storyDriver.nextID {
			return driverReply{}, fmt.Errorf("driver replied to request %d, want %d", reply.ID, storyDriver.nextID)
		}
		if !reply.OK {
			return driverReply{}, fmt.Errorf("driver: %s", reply.Error)
		}
		return reply, nil
	case <-time.After(driverReplyTimeout):
		return driverReply{}, fmt.Errorf("driver sent no reply to %s within %s", request, driverReplyTimeout)
	}
}

// stop closes the driver's stdin, which tells it to exit, and kills it when it has not exited in time.
func (d *driver) stop() error {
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
