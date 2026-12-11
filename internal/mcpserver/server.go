// Package mcpserver is `storytime mcp`: an MCP server whose tools let an agent explore an app live, write the run
// stories that reproduce what it did, run them and render their page.
package mcpserver

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.yaml.in/yaml/v3"

	"github.com/CLBRITTON2/storytime/internal/render"
	"github.com/CLBRITTON2/storytime/internal/run"
	"github.com/CLBRITTON2/storytime/internal/story"
)

//go:embed guide.md
var guideText string

//go:embed instructions.md
var instructionsText string

const logLinesShown = 20

const runLogLinesShown = 40

// examplesMarker in guide.md is where the guide tool says where the storytime examples are.
const examplesMarker = "{{examples}}"

// Serve runs the server on transport until the client disconnects, then stops the drivers it started. examplesDir is
// the storytime examples folder the guide points to.
func Serve(ctx context.Context, transport mcp.Transport, commands DriverCommands, examplesDir string, driverLog io.Writer) error {
	explore, err := newExplorer(commands, driverLog)
	if err != nil {
		return err
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "storytime", Version: "0.1.0"},
		&mcp.ServerOptions{Instructions: instructionsText})
	addGuideTool(server, examplesDir)
	addDriverTools(server, explore)
	addControlTools(server, explore)
	addCaptureTools(server, explore)
	addStoryTools(server, explore)
	serveErr := server.Run(ctx, transport)
	return errors.Join(serveErr, explore.stopAll())
}

type guideInput struct{}

type driverStart struct {
	Driver  string     `json:"driver" jsonschema:"the name steps use, such as app or web"`
	Kind    DriverKind `json:"kind" jsonschema:"windows or web"`
	Browser string     `json:"browser,omitempty" jsonschema:"web only: a Chromium exe or firefox; default Edge"`
	Folder  string     `json:"folder" jsonschema:"absolute stories folder"`
}

type driverStop struct {
	Driver string `json:"driver" jsonschema:"driver name"`
}

type controlsInput struct {
	Driver string `json:"driver" jsonschema:"driver name"`
	Window string `json:"window" jsonschema:"part of the window or page title"`
	Name   string `json:"name,omitempty" jsonschema:"part of the name, any case"`
	Kind   string `json:"kind,omitempty" jsonschema:"UI Automation type (Button, Edit) or page role (button, link)"`
}

type controlInput struct {
	Driver string `json:"driver" jsonschema:"driver name"`
	Window string `json:"window" jsonschema:"part of the window or page title"`
	ID     string `json:"id,omitempty" jsonschema:"AutomationId, element id or data-testid; id or name"`
	Name   string `json:"name,omitempty" jsonschema:"whole name, label or visible text; id or name"`
}

type typeInput struct {
	controlInput
	Text  string   `json:"text,omitempty" jsonschema:"text to type; text or from"`
	From  string   `json:"from,omitempty" jsonschema:"command whose stdout is typed; gets STORYTIME_WINDOW_TEXT; text or from"`
	Shell []string `json:"shell,omitempty" jsonschema:"with from: the story's shell"`
}

type pickInput struct {
	controlInput
	Item string `json:"item" jsonschema:"item name"`
}

type downloadInput struct {
	controlInput
	Path string `json:"path" jsonschema:"save path, relative to the stories folder"`
}

type launchInput struct {
	Driver    string   `json:"driver" jsonschema:"windows driver name"`
	Program   string   `json:"program" jsonschema:"name on PATH, or path"`
	Arguments []string `json:"arguments,omitempty" jsonschema:"program arguments"`
}

type openInput struct {
	Driver string `json:"driver" jsonschema:"web driver name"`
	URL    string `json:"url" jsonschema:"URL, or file relative to the stories folder"`
}

type shotInput struct {
	Driver string `json:"driver" jsonschema:"driver name"`
	Window string `json:"window" jsonschema:"part of the window or page title"`
}

type logInput struct {
	File   string `json:"file" jsonschema:"absolute log file path"`
	Name   string `json:"name" jsonschema:"name shown on the card"`
	Match  string `json:"match" jsonschema:"Go regexp with groups time and text"`
	OK     string `json:"ok,omitempty" jsonschema:"Go regexp for green lines"`
	Failed string `json:"failed,omitempty" jsonschema:"Go regexp for red lines"`
}

type commandInput struct {
	Shell   []string `json:"shell" jsonschema:"the story's shell"`
	Command string   `json:"command" jsonschema:"command"`
	Folder  string   `json:"folder" jsonschema:"absolute stories folder"`
}

type storyRun struct {
	Story string `json:"story" jsonschema:"absolute run story path"`
	Out   string `json:"out" jsonschema:"absolute output folder"`
}

type pageRender struct {
	Page     string         `json:"page" jsonschema:"absolute page file path"`
	Audience story.Audience `json:"audience" jsonschema:"engineer, guide or overview"`
	Out      string         `json:"out" jsonschema:"absolute output folder"`
}

// exploredStep is how an action that worked is handed back: the start of a run story step.
type exploredStep struct {
	Driver string         `yaml:"driver,omitempty"`
	Do     []story.Action `yaml:"do"`
}

func addGuideTool(server *mcp.Server, examplesDir string) {
	mcp.AddTool(server, &mcp.Tool{Name: "guide", Description: "Return the steps, file formats and checklist. Call it first."},
		func(_ context.Context, _ *mcp.CallToolRequest, _ guideInput) (*mcp.CallToolResult, any, error) {
			guide, err := guideWithExamples(examplesDir)
			if err != nil {
				return nil, nil, err
			}
			return textResult(guide), nil, nil
		})
}

// guideWithExamples is guide.md with the sentence that says where the examples are, or that their folder is missing.
func guideWithExamples(examplesDir string) (string, error) {
	var sentence string
	_, err := os.Stat(examplesDir)
	if errors.Is(err, fs.ErrNotExist) {
		sentence = fmt.Sprintf("Their folder, `%s`, is missing, so go on without them.", examplesDir)
	} else if err != nil {
		return "", fmt.Errorf("read the examples folder: %w", err)
	} else {
		sentence = fmt.Sprintf("They are the folders in `%s`, one per example.", examplesDir)
	}
	return strings.Replace(guideText, examplesMarker, sentence, 1), nil
}

func addDriverTools(server *mcp.Server, explore *explorer) {
	mcp.AddTool(server, &mcp.Tool{Name: "start_driver", Description: "Start a named driver that stays open; return its drivers line."},
		func(_ context.Context, _ *mcp.CallToolRequest, input driverStart) (*mcp.CallToolResult, any, error) {
			commandLine, err := explore.startDriver(input.Driver, input.Kind, input.Browser, input.Folder)
			if err != nil {
				return nil, nil, err
			}
			encoded, err := yaml.Marshal(map[string]map[string][]string{"drivers": {input.Driver: commandLine}})
			if err != nil {
				return nil, nil, err
			}
			return textResult(yamlText("Started. The story's drivers line for it:", encoded)), nil, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "stop_driver", Description: "Stop a driver; return the windows it closed."},
		func(_ context.Context, _ *mcp.CallToolRequest, input driverStop) (*mcp.CallToolResult, any, error) {
			closed, err := explore.stopDriver(input.Driver)
			if err != nil {
				return nil, nil, err
			}
			return textResult(strings.TrimSpace("Stopped.\n" + closed)), nil, nil
		})
}

func addControlTools(server *mcp.Server, explore *explorer) {
	mcp.AddTool(server, &mcp.Tool{Name: "list_controls", Description: "List a window's controls matching name or kind: kind, id and name per line."},
		func(_ context.Context, _ *mcp.CallToolRequest, input controlsInput) (*mcp.CallToolResult, any, error) {
			filter := run.ControlFilter{Window: input.Window, Name: input.Name, Kind: input.Kind}
			reply, err := call(explore, input.Driver, run.ControlsAction, filter)
			if err != nil {
				return nil, nil, err
			}
			return textResult(reply.Text), nil, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "click", Description: "Click a control; return the step YAML."},
		func(_ context.Context, _ *mcp.CallToolRequest, input controlInput) (*mcp.CallToolResult, any, error) {
			control := input.control()
			if _, err := call(explore, input.Driver, story.ClickAction, control); err != nil {
				return nil, nil, err
			}
			return stepResult(input.Driver, story.Action{Click: &control})
		})
	mcp.AddTool(server, &mcp.Tool{Name: "type", Description: "Replace a control's text; return the step YAML."},
		func(_ context.Context, _ *mcp.CallToolRequest, input typeInput) (*mcp.CallToolResult, any, error) {
			typed := story.TypedText{Control: input.control(), Text: input.Text, From: input.From}
			if problem := story.TypeProblem(typed); problem != "" {
				return nil, nil, errors.New(problem)
			}
			if typed.From == "" {
				if _, err := call(explore, input.Driver, story.TypeAction, typed); err != nil {
					return nil, nil, err
				}
				return stepResult(input.Driver, story.Action{Type: &typed})
			}
			if len(input.Shell) == 0 {
				return nil, nil, errors.New("from runs through shell, and shell is empty")
			}
			if err := explore.typeFromCommand(input.Driver, typed, input.Shell); err != nil {
				return nil, nil, err
			}
			return stepResult(input.Driver, story.Action{Type: &typed})
		})
	mcp.AddTool(server, &mcp.Tool{Name: "pick", Description: "Pick an item in a combo box or list; return the step YAML."},
		func(_ context.Context, _ *mcp.CallToolRequest, input pickInput) (*mcp.CallToolResult, any, error) {
			picked := story.PickedItem{Control: input.control(), Item: input.Item}
			if _, err := call(explore, input.Driver, story.PickAction, picked); err != nil {
				return nil, nil, err
			}
			return stepResult(input.Driver, story.Action{Pick: &picked})
		})
	mcp.AddTool(server, &mcp.Tool{Name: "launch", Description: "Start a program on the screen; return the step YAML."},
		func(_ context.Context, _ *mcp.CallToolRequest, input launchInput) (*mcp.CallToolResult, any, error) {
			launched := story.ProgramLaunch{Program: input.Program, Arguments: input.Arguments}
			if _, err := call(explore, input.Driver, story.LaunchAction, launched); err != nil {
				return nil, nil, err
			}
			return stepResult(input.Driver, story.Action{Launch: &launched})
		})
	mcp.AddTool(server, &mcp.Tool{Name: "open", Description: "Open a page in a new web tab; return the step YAML."},
		func(_ context.Context, _ *mcp.CallToolRequest, input openInput) (*mcp.CallToolResult, any, error) {
			opened := story.PageOpen{URL: input.URL}
			if _, err := call(explore, input.Driver, story.OpenAction, opened); err != nil {
				return nil, nil, err
			}
			return stepResult(input.Driver, story.Action{Open: &opened})
		})
	mcp.AddTool(server, &mcp.Tool{Name: "download", Description: "Click a control and save its download; return the step YAML."},
		func(_ context.Context, _ *mcp.CallToolRequest, input downloadInput) (*mcp.CallToolResult, any, error) {
			download := story.FileDownload{Control: input.control(), Path: input.Path}
			reply, err := call(explore, input.Driver, story.DownloadAction, download)
			if err != nil {
				return nil, nil, err
			}
			saved := &mcp.TextContent{Text: "Saved to " + strings.Join(reply.Files, ", ")}
			return stepResult(input.Driver, story.Action{Download: &download}, saved)
		})
}

func addCaptureTools(server *mcp.Server, explore *explorer) {
	mcp.AddTool(server, &mcp.Tool{Name: "shot", Description: "Shoot a whole window or page; return the image, its text and the step YAML."},
		func(_ context.Context, _ *mcp.CallToolRequest, input shotInput) (*mcp.CallToolResult, any, error) {
			shotPath := explore.nextShotPath()
			request := run.ShotRequest{WindowShot: story.WindowShot{Window: input.Window}, Path: shotPath}
			reply, err := call(explore, input.Driver, story.ShotAction, request)
			if err != nil {
				return nil, nil, err
			}
			image, err := os.ReadFile(shotPath)
			if err != nil {
				return nil, nil, fmt.Errorf("the driver replied, and its shot cannot be read: %w", err)
			}
			shown := []mcp.Content{&mcp.ImageContent{Data: image, MIMEType: "image/png"},
				&mcp.TextContent{Text: "Its text:\n" + reply.Text}}
			if reply.URL != "" {
				shown = append(shown, &mcp.TextContent{Text: "It becomes a browser card showing " + reply.URL})
			}
			return stepResult(input.Driver, story.Action{Shot: &story.WindowShot{Window: input.Window}}, shown...)
		})
	mcp.AddTool(server, &mcp.Tool{Name: "read_log", Description: fmt.Sprintf("Return a log's last %d "+
		"lines as a card shows them, and the step YAML.", logLinesShown)},
		func(_ context.Context, _ *mcp.CallToolRequest, input logInput) (*mcp.CallToolResult, any, error) {
			if !filepath.IsAbs(input.File) {
				return nil, nil, fmt.Errorf("file %q is not an absolute path", input.File)
			}
			excerpt := story.LogExcerpt{File: input.File, Name: input.Name, Match: input.Match, OK: input.OK, Failed: input.Failed}
			if problem := story.LogProblem(excerpt); problem != "" {
				return nil, nil, errors.New(problem)
			}
			lines, err := run.ReadLogLines(excerpt, input.File, 0)
			if err != nil {
				return nil, nil, err
			}
			if len(lines) > logLinesShown {
				lines = lines[len(lines)-logLinesShown:]
			}
			shown, err := yaml.Marshal(lines)
			if err != nil {
				return nil, nil, err
			}
			text := fmt.Sprintf("Its last lines, %d at most:\n%s", logLinesShown, shown)
			return stepResult("", story.Action{Log: &excerpt}, &mcp.TextContent{Text: text})
		})
	mcp.AddTool(server, &mcp.Tool{Name: "run_command", Description: "Run a command as a story does; return its output and the step YAML."},
		func(_ context.Context, _ *mcp.CallToolRequest, input commandInput) (*mcp.CallToolResult, any, error) {
			if len(input.Shell) == 0 {
				return nil, nil, errors.New("shell is empty")
			}
			output, err := run.RunShellCommand(input.Shell, input.Command, input.Folder, io.Discard)
			if err != nil {
				return nil, nil, err
			}
			return stepResult("", story.Action{Command: input.Command}, &mcp.TextContent{Text: "Its output:\n" + output})
		})
}

func addStoryTools(server *mcp.Server, explore *explorer) {
	mcp.AddTool(server, &mcp.Tool{Name: "run_story", Description: "Stop the explore drivers, run a story; return its manifest and shots."},
		func(_ context.Context, _ *mcp.CallToolRequest, input storyRun) (*mcp.CallToolResult, any, error) {
			closed, err := explore.stopEveryDriver()
			if err != nil {
				return nil, nil, fmt.Errorf("stop the explore drivers before the run: %w", err)
			}
			closedText := ""
			if closed != "" {
				closedText = "Before the run, the explore drivers closed what exploring opened:\n" + closed + "\n"
			}
			if err := run.Run(input.Story, input.Out); err != nil {
				runLogPath := filepath.Join(input.Out, "run.log")
				content, readErr := os.ReadFile(runLogPath)
				if readErr != nil {
					return nil, nil, errors.Join(err, readErr)
				}
				lines := strings.Split(strings.TrimRight(string(content), "\n"), "\n")
				if len(lines) > runLogLinesShown {
					lines = lines[len(lines)-runLogLinesShown:]
				}
				return nil, nil, fmt.Errorf("%s%w\nthe last lines of %s:\n%s", closedText, err, runLogPath, strings.Join(lines, "\n"))
			}
			shots, err := filepath.Glob(filepath.Join(input.Out, "shots", "*.png"))
			if err != nil {
				return nil, nil, err
			}
			text := closedText + fmt.Sprintf("Every step passed. Manifest: %s\nOpen each shot: %s", filepath.Join(input.Out, "manifest.yaml"),
				strings.Join(shots, "\n"))
			return textResult(text), nil, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "render_page", Description: "Render a page for one audience; return the page.png path."},
		func(_ context.Context, _ *mcp.CallToolRequest, input pageRender) (*mcp.CallToolResult, any, error) {
			if err := render.RenderPage(input.Page, input.Audience, input.Out); err != nil {
				return nil, nil, err
			}
			return textResult("Rendered. Open " + filepath.Join(input.Out, "page.png")), nil, nil
		})
}

func (c controlInput) control() story.Control {
	return story.Control{Window: c.Window, ID: c.ID, Name: c.Name}
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func yamlText(heading string, encoded []byte) string {
	return heading + "\n```yaml\n" + string(encoded) + "```"
}

// stepResult hands back the action that worked as a run story step, with its driver when it has one, then more.
func stepResult(driver string, action story.Action, more ...mcp.Content) (*mcp.CallToolResult, any, error) {
	encoded, err := yaml.Marshal([]exploredStep{{Driver: driver, Do: []story.Action{action}}})
	if err != nil {
		return nil, nil, err
	}
	step := &mcp.TextContent{Text: yamlText("Worked. As a run story step:", encoded)}
	return &mcp.CallToolResult{Content: append([]mcp.Content{step}, more...)}, nil, nil
}
