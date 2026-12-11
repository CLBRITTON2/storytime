package mcpserver

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/CLBRITTON2/storytime/internal/run"
	"github.com/CLBRITTON2/storytime/internal/story"
)

type DriverKind string

const (
	WindowsDriver DriverKind = "windows"
	WebDriver     DriverKind = "web"
)

// DriverCommands holds the command line that starts each kind of driver. A web driver's --browser goes after it.
type DriverCommands map[DriverKind][]string

// BuiltDrivers is where a storytime clone keeps its drivers, next to a storytime.exe built in the clone's root.
func BuiltDrivers(cloneDir string) DriverCommands {
	return DriverCommands{
		WindowsDriver: {filepath.Join(cloneDir, "drivers", "windows", "bin", "driver.exe")},
		WebDriver:     {"node", filepath.Join(cloneDir, "drivers", "web", "driver.ts")},
	}
}

// exploreDriver is a driver the explore tools started, its kind, since only a Windows driver closes what it opened, and
// the stories folder it runs in.
type exploreDriver struct {
	driver *run.Driver
	kind   DriverKind
	folder string
}

// explorer keeps the drivers the explore tools started, by name, open between tool calls.
type explorer struct {
	mutex    sync.Mutex
	commands DriverCommands
	drivers  map[string]exploreDriver
	// shotDir holds the explore shots, which go back to the agent as images and are not kept.
	shotDir   string
	shotCount int
	// driverLog gets each driver's stderr, which says how each action acted.
	driverLog io.Writer
}

func newExplorer(commands DriverCommands, driverLog io.Writer) (*explorer, error) {
	shotDir, err := os.MkdirTemp("", "storytime-explore-")
	if err != nil {
		return nil, err
	}
	return &explorer{commands: commands, drivers: map[string]exploreDriver{}, shotDir: shotDir, driverLog: driverLog}, nil
}

// startDriver returns the command line it started, which is the driver's line in a story's drivers.
func (e *explorer) startDriver(name string, kind DriverKind, browser string, folder string) ([]string, error) {
	e.mutex.Lock()
	defer e.mutex.Unlock()
	if _, running := e.drivers[name]; running {
		return nil, fmt.Errorf("a driver named %q runs already: stop it first", name)
	}
	command, known := e.commands[kind]
	if !known {
		return nil, fmt.Errorf("kind is %q, want %s or %s", kind, WindowsDriver, WebDriver)
	}
	commandLine := append([]string{}, command...)
	if browser != "" {
		if kind != WebDriver {
			return nil, fmt.Errorf("browser is for the %s driver only, and this one is %s", WebDriver, kind)
		}
		commandLine = append(commandLine, "--browser", browser)
	}
	if !filepath.IsAbs(folder) {
		return nil, fmt.Errorf("folder %q is not an absolute path", folder)
	}
	started, err := run.StartDriver(commandLine, folder, e.driverLog)
	if err != nil {
		return nil, err
	}
	e.drivers[name] = exploreDriver{driver: started, kind: kind, folder: folder}
	return commandLine, nil
}

func (e *explorer) stopDriver(name string) (string, error) {
	e.mutex.Lock()
	defer e.mutex.Unlock()
	started, running := e.drivers[name]
	if !running {
		return "", fmt.Errorf("no driver named %q runs", name)
	}
	delete(e.drivers, name)
	return closeOpenedAndStop(started)
}

func (e *explorer) stopEveryDriver() (string, error) {
	e.mutex.Lock()
	defer e.mutex.Unlock()
	var closedLines []string
	var stopErrs []error
	for _, name := range slices.Sorted(maps.Keys(e.drivers)) {
		closed, err := closeOpenedAndStop(e.drivers[name])
		if err != nil {
			stopErrs = append(stopErrs, fmt.Errorf("driver %s: %w", name, err))
		}
		for line := range strings.Lines(closed) {
			closedLines = append(closedLines, name+": "+strings.TrimRight(line, "\n"))
		}
	}
	e.drivers = map[string]exploreDriver{}
	return strings.Join(closedLines, "\n"), errors.Join(stopErrs...)
}

func (e *explorer) stopAll() error {
	_, stopErr := e.stopEveryDriver()
	return errors.Join(stopErr, os.RemoveAll(e.shotDir))
}

// closeOpenedAndStop has a Windows driver close the windows opened since it started before it stops, so a story run
// next starts from the same screen as a clean run.
func closeOpenedAndStop(started exploreDriver) (string, error) {
	if started.kind != WindowsDriver {
		return "", started.driver.Stop()
	}
	reply, closeErr := run.CallDriver(started.driver, run.CloseOpenedWindowsAction, run.NoArgs{})
	if closeErr != nil {
		return "", errors.Join(fmt.Errorf("close the windows opened while exploring: %w", closeErr), started.driver.Stop())
	}
	return reply.Text, started.driver.Stop()
}

// call holds the explorer's lock for the whole request, since a driver answers one request at a time.
func call[Args run.DriverArgs](e *explorer, name string, action story.ActionName, args Args) (run.DriverReply, error) {
	e.mutex.Lock()
	defer e.mutex.Unlock()
	started, running := e.drivers[name]
	if !running {
		return run.DriverReply{}, fmt.Errorf("no driver named %q runs: start it with start_driver", name)
	}
	return run.CallDriver(started.driver, action, args)
}

// typeFromCommand holds the explorer's lock from reading the window's text to typing the command's output, as call
// does for one request. The command runs in the driver's stories folder.
func (e *explorer) typeFromCommand(name string, typed story.TypedText, shell []string) error {
	e.mutex.Lock()
	defer e.mutex.Unlock()
	started, running := e.drivers[name]
	if !running {
		return fmt.Errorf("no driver named %q runs: start it with start_driver", name)
	}
	return run.TypeFromCommand(started.driver, typed, shell, started.folder, io.Discard)
}

func (e *explorer) nextShotPath() string {
	e.mutex.Lock()
	defer e.mutex.Unlock()
	e.shotCount++
	return filepath.Join(e.shotDir, fmt.Sprintf("shot-%03d.png", e.shotCount))
}
