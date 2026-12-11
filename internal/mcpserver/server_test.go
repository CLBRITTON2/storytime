package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/CLBRITTON2/storytime/internal/run"
	"github.com/CLBRITTON2/storytime/internal/story"
)

// TestMain lets the test binary stand in for a driver when STORYTIME_TEST_HELPER is set, or for a shell that prints
// its command when its first argument is "shell".
func TestMain(m *testing.M) {
	if os.Getenv("STORYTIME_TEST_HELPER") == "" {
		os.Exit(m.Run())
	}
	if len(os.Args) > 1 && os.Args[1] == "shell" {
		fmt.Println(os.Args[2])
		os.Exit(0)
	}
	os.Exit(runFakeDriver())
}

func TestServer(t *testing.T) {
	t.Run("serverListsEveryTool", serverListsEveryTool)
	t.Run("instructionsPointToTheGuide", instructionsPointToTheGuide)
	t.Run("clickThatWorkedReturnsItsStepWithTheDriver", clickThatWorkedReturnsItsStepWithTheDriver)
	t.Run("typeThatWorkedReturnsItsTypeStep", typeThatWorkedReturnsItsTypeStep)
	t.Run("typeFromReturnsItsTypeStepWithFrom", typeFromReturnsItsTypeStepWithFrom)
	t.Run("typeFromRefusesAnEmptyShell", typeFromRefusesAnEmptyShell)
	t.Run("typeRefusesTextWithFrom", typeRefusesTextWithFrom)
	t.Run("pickThatWorkedReturnsItsPickStep", pickThatWorkedReturnsItsPickStep)
	t.Run("openThatWorkedReturnsItsOpenStep", openThatWorkedReturnsItsOpenStep)
	t.Run("downloadReturnsItsStepAndWhereTheFileWent", downloadReturnsItsStepAndWhereTheFileWent)
	t.Run("clickThatFailedReturnsTheDriversError", clickThatFailedReturnsTheDriversError)
	t.Run("shotReturnsTheImageAndTheWindowText", shotReturnsTheImageAndTheWindowText)
	t.Run("listControlsReturnsTheDriversList", listControlsReturnsTheDriversList)
	t.Run("actionOnADriverNotStartedFails", actionOnADriverNotStartedFails)
	t.Run("startDriverRefusesADriverNameInUse", startDriverRefusesADriverNameInUse)
	t.Run("stoppedDriverNameCanStartAgain", stoppedDriverNameCanStartAgain)
	t.Run("runCommandReturnsItsOutputAndTheCommandStep", runCommandReturnsItsOutputAndTheCommandStep)
	t.Run("runCommandRefusesAnEmptyShell", runCommandRefusesAnEmptyShell)
	t.Run("readLogReturnsEveryLineAndTheLogAction", readLogReturnsEveryLineAndTheLogAction)
	t.Run("runStoryThatPassedListsTheManifestAndEachShot", runStoryThatPassedListsTheManifestAndEachShot)
	t.Run("runStoryThatFailedReturnsTheErrorAndTheEndOfRunLog", runStoryThatFailedReturnsTheErrorAndTheEndOfRunLog)
	t.Run("renderPageRefusesAnUnknownAudience", renderPageRefusesAnUnknownAudience)
	t.Run("startDriverReturnsTheWebDriversLineWithItsBrowser", startDriverReturnsTheWebDriversLineWithItsBrowser)
	t.Run("startDriverRefusesARelativeFolder", startDriverRefusesARelativeFolder)
	t.Run("launchThatWorkedReturnsItsLaunchStep", launchThatWorkedReturnsItsLaunchStep)
	t.Run("guideNamesTheExamplesFolder", guideNamesTheExamplesFolder)
	t.Run("guideSaysTheExamplesFolderIsMissing", guideSaysTheExamplesFolderIsMissing)
	t.Run("stopDriverNamesTheWindowsItClosed", stopDriverNamesTheWindowsItClosed)
	t.Run("runStoryClosesWhatExploringOpened", runStoryClosesWhatExploringOpened)
}

type fakeRequest struct {
	ID     int              `json:"id"`
	Action story.ActionName `json:"action"`
	Args   json.RawMessage  `json:"args"`
}

// runFakeDriver writes a shot's path and replies with the text "Notepad text", writes "a token" to a download's path,
// lists one control for any filter, names Notepad as the window it closed, fails a click on the control with id
// "missing" and succeeds at everything else.
func runFakeDriver() int {
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request fakeRequest
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		reply := run.DriverReply{ID: request.ID, OK: true}
		switch request.Action {
		case story.ClickAction:
			var control story.Control
			if err := json.Unmarshal(request.Args, &control); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if control.ID == "missing" {
				reply = run.DriverReply{ID: request.ID, Error: "no control with id missing"}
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
		case run.ControlsAction:
			reply.Text = `Edit id="Note" name="Text editor"`
		case story.ShotAction:
			var shot run.ShotRequest
			if err := json.Unmarshal(request.Args, &shot); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if err := os.WriteFile(shot.Path, []byte("png"), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			reply.Files = []string{shot.Path}
			reply.Text = "Notepad text"
		case run.CloseOpenedWindowsAction:
			reply.Text = `closed "Untitled - Notepad"`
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

// connect serves the server to an in-memory client whose windows and web drivers are the fake one, and returns a folder for
// the driver to run in, which outlives the server.
func connect(t *testing.T) (*mcp.ClientSession, string) {
	t.Setenv("STORYTIME_TEST_HELPER", "1")
	testBinary, err := os.Executable()
	require.NoError(t, err)
	return connectTo(t, DriverCommands{WindowsDriver: {testBinary}, WebDriver: {testBinary}}, t.TempDir())
}

// connectTo serves the server with commands and examplesDir to an in-memory client, and returns a folder for the
// driver to run in, which outlives the server.
func connectTo(t *testing.T, commands DriverCommands, examplesDir string) (*mcp.ClientSession, string) {
	folder := t.TempDir()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, serverTransport, commands, examplesDir, io.Discard) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(context.Background(), clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, session.Close())
		cancel()
		<-served
	})
	return session, folder
}

type toolInput interface {
	guideInput | driverStart | driverStop | controlInput | controlsInput | typeInput | pickInput | openInput |
		downloadInput | shotInput | logInput | commandInput | storyRun | pageRender | launchInput
}

func callTool[Input toolInput](t *testing.T, session *mcp.ClientSession, name string, input Input) *mcp.CallToolResult {
	called, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: input})
	require.NoError(t, err)
	return called
}

func texts(result *mcp.CallToolResult) string {
	var shown []string
	for _, content := range result.Content {
		if text, isText := content.(*mcp.TextContent); isText {
			shown = append(shown, text.Text)
		}
	}
	return strings.Join(shown, "\n")
}

func startWindowsDriver(t *testing.T, session *mcp.ClientSession, folder string) {
	started := callTool(t, session, "start_driver", driverStart{Driver: "windows", Kind: WindowsDriver, Folder: folder})
	startedText := texts(started)
	require.False(t, started.IsError, startedText)
}

func serverListsEveryTool(t *testing.T) {
	session, _ := connect(t)

	listed, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)

	var names []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	wantNames := []string{"click", "download", "guide", "launch", "list_controls", "open", "pick", "read_log", "render_page",
		"run_command", "run_story", "shot", "start_driver", "stop_driver", "type"}
	require.Equal(t, wantNames, names)
}

func instructionsPointToTheGuide(t *testing.T) {
	session, _ := connect(t)

	instructions := session.InitializeResult().Instructions
	guide := callTool(t, session, "guide", guideInput{})

	require.Contains(t, instructions, "Call `guide` before anything else")
	guideText := texts(guide)
	require.Contains(t, guideText, "## Checklist")
}

func clickThatWorkedReturnsItsStepWithTheDriver(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	clicked := callTool(t, session, "click", controlInput{Driver: "windows", Window: "Notepad", Name: "File"})

	shown := texts(clicked)
	require.False(t, clicked.IsError, shown)
	require.Contains(t, shown, "- driver: windows\n  do:\n    - click:\n        window: Notepad\n        name: File\n")
}

func typeThatWorkedReturnsItsTypeStep(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	typed := callTool(t, session, "type", typeInput{controlInput: controlInput{Driver: "windows", Window: "Notepad",
		ID: "Note"}, Text: "Eggs"})

	shown := texts(typed)
	require.False(t, typed.IsError, shown)
	require.Contains(t, shown, "    - type:\n        window: Notepad\n        id: Note\n        text: Eggs\n")
}

func typeFromReturnsItsTypeStepWithFrom(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)
	testBinary, err := os.Executable()
	require.NoError(t, err)

	typed := callTool(t, session, "type", typeInput{controlInput: controlInput{Driver: "windows", Window: "Notepad",
		ID: "Note"}, From: "./code.ps1", Shell: []string{testBinary, "shell"}})

	shown := texts(typed)
	require.False(t, typed.IsError, shown)
	require.Contains(t, shown, "    - type:\n        window: Notepad\n        id: Note\n        from: ./code.ps1\n")
}

func typeFromRefusesAnEmptyShell(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	typed := callTool(t, session, "type", typeInput{controlInput: controlInput{Driver: "windows", Window: "Notepad",
		ID: "Note"}, From: "./code.ps1"})

	shown := texts(typed)
	require.True(t, typed.IsError)
	require.Contains(t, shown, "shell is empty")
}

func typeRefusesTextWithFrom(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	typed := callTool(t, session, "type", typeInput{controlInput: controlInput{Driver: "windows", Window: "Notepad",
		ID: "Note"}, Text: "Eggs", From: "./code.ps1"})

	shown := texts(typed)
	require.True(t, typed.IsError)
	require.Contains(t, shown, "set exactly one")
}

func pickThatWorkedReturnsItsPickStep(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	picked := callTool(t, session, "pick", pickInput{controlInput: controlInput{Driver: "windows", Window: "Notepad",
		Name: "Font"}, Item: "Arial"})

	shown := texts(picked)
	require.False(t, picked.IsError, shown)
	require.Contains(t, shown, "    - pick:\n        window: Notepad\n        name: Font\n        item: Arial\n")
}

func openThatWorkedReturnsItsOpenStep(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	opened := callTool(t, session, "open", openInput{Driver: "windows", URL: "http://hello.test/"})

	shown := texts(opened)
	require.False(t, opened.IsError, shown)
	require.Contains(t, shown, "    - open:\n        url: http://hello.test/\n")
}

func downloadReturnsItsStepAndWhereTheFileWent(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	downloaded := callTool(t, session, "download", downloadInput{controlInput: controlInput{Driver: "windows",
		Window: "Identities", Name: "Download JWT"}, Path: "laptop.jwt"})

	shown := texts(downloaded)
	require.False(t, downloaded.IsError, shown)
	require.Contains(t, shown, "    - download:\n        window: Identities\n        name: Download JWT\n        path: laptop.jwt\n")
	require.Contains(t, shown, "Saved to laptop.jwt")
	token, err := os.ReadFile(filepath.Join(folder, "laptop.jwt"))
	require.NoError(t, err)
	require.Equal(t, "a token", string(token))
}

func clickThatFailedReturnsTheDriversError(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	clicked := callTool(t, session, "click", controlInput{Driver: "windows", Window: "Notepad", ID: "missing"})

	shown := texts(clicked)
	require.True(t, clicked.IsError)
	require.Contains(t, shown, "no control with id missing")
}

func shotReturnsTheImageAndTheWindowText(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	shot := callTool(t, session, "shot", shotInput{Driver: "windows", Window: "Notepad"})

	shown := texts(shot)
	require.False(t, shot.IsError, shown)
	var images [][]byte
	for _, content := range shot.Content {
		if image, isImage := content.(*mcp.ImageContent); isImage {
			images = append(images, image.Data)
		}
	}
	require.Equal(t, [][]byte{[]byte("png")}, images)
	require.Contains(t, shown, "Its text:\nNotepad text")
	require.Contains(t, shown, "- shot:\n        window: Notepad\n")
}

func listControlsReturnsTheDriversList(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	listed := callTool(t, session, "list_controls", controlsInput{Driver: "windows", Window: "Notepad", Kind: "Edit"})

	shown := texts(listed)
	require.False(t, listed.IsError, shown)
	require.Equal(t, `Edit id="Note" name="Text editor"`, shown)
}

func actionOnADriverNotStartedFails(t *testing.T) {
	session, _ := connect(t)

	clicked := callTool(t, session, "click", controlInput{Driver: "web", Window: "Page", Name: "Go"})

	shown := texts(clicked)
	require.True(t, clicked.IsError)
	require.Contains(t, shown, `no driver named "web" runs`)
}

func startDriverRefusesADriverNameInUse(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	again := callTool(t, session, "start_driver", driverStart{Driver: "windows", Kind: WindowsDriver, Folder: folder})

	shown := texts(again)
	require.True(t, again.IsError)
	require.Contains(t, shown, `a driver named "windows" runs already`)
}

func stoppedDriverNameCanStartAgain(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	stopped := callTool(t, session, "stop_driver", driverStop{Driver: "windows"})
	again := callTool(t, session, "start_driver", driverStart{Driver: "windows", Kind: WindowsDriver, Folder: folder})

	stoppedText := texts(stopped)
	require.False(t, stopped.IsError, stoppedText)
	againText := texts(again)
	require.False(t, again.IsError, againText)
}

func runCommandReturnsItsOutputAndTheCommandStep(t *testing.T) {
	session, folder := connect(t)
	testBinary, err := os.Executable()
	require.NoError(t, err)

	ran := callTool(t, session, "run_command", commandInput{Shell: []string{testBinary, "shell"}, Command: "hello",
		Folder: folder})

	shown := texts(ran)
	require.False(t, ran.IsError, shown)
	require.Contains(t, shown, "- do:\n    - command: hello\n")
	require.Contains(t, shown, "Its output:\nhello")
}

func runCommandRefusesAnEmptyShell(t *testing.T) {
	session, folder := connect(t)

	ran := callTool(t, session, "run_command", commandInput{Command: "hello", Folder: folder})

	shown := texts(ran)
	require.True(t, ran.IsError)
	require.Contains(t, shown, "shell is empty")
}

func readLogReturnsEveryLineAndTheLogAction(t *testing.T) {
	session, _ := connect(t)
	logPath := filepath.Join(t.TempDir(), "app.log")
	require.NoError(t, os.WriteFile(logPath, []byte("10:00 started\nnoise\n10:01 saved\n"), 0o644))

	read := callTool(t, session, "read_log", logInput{File: logPath, Name: "App log",
		Match: `^(?P<time>\S+) (?P<text>.+)$`})

	shown := texts(read)
	require.False(t, read.IsError, shown)
	require.Contains(t, shown, "- time: \"10:01\"\n  text: saved")
	require.Contains(t, shown, "- text: noise")
	require.Contains(t, shown, "- do:\n    - log:\n        file: "+logPath)
}

// writeStory writes a run story whose shell and driver are the test binary, with steps, and returns its path.
func writeStory(t *testing.T, folder string, steps string) string {
	testBinary, err := os.Executable()
	require.NoError(t, err)
	storyPath := filepath.Join(folder, "story.yaml")
	content := fmt.Sprintf("title: T\nwho: W\nshell: [%q, shell]\ndrivers: {windows: [%q]}\nsteps:\n%s", testBinary,
		testBinary, steps)
	require.NoError(t, os.WriteFile(storyPath, []byte(content), 0o644))
	return storyPath
}

func runStoryThatPassedListsTheManifestAndEachShot(t *testing.T) {
	session, folder := connect(t)
	storyPath := writeStory(t, folder, "  - do: [{shot: {window: Notepad}}]\n    caption: Sam opens Notepad.\n")
	outDir := filepath.Join(folder, "out")

	ran := callTool(t, session, "run_story", storyRun{Story: storyPath, Out: outDir})

	shown := texts(ran)
	require.False(t, ran.IsError, shown)
	require.Contains(t, shown, "Manifest: "+filepath.Join(outDir, "manifest.yaml"))
	require.Contains(t, shown, filepath.Join(outDir, "shots", "step-01.png"))
}

func runStoryThatFailedReturnsTheErrorAndTheEndOfRunLog(t *testing.T) {
	session, folder := connect(t)
	storyPath := writeStory(t, folder, "  - do: [{click: {window: Notepad, id: missing}}, {shot: {window: Notepad}}]\n"+
		"    caption: Sam clicks.\n")
	outDir := filepath.Join(folder, "out")

	ran := callTool(t, session, "run_story", storyRun{Story: storyPath, Out: outDir})

	shown := texts(ran)
	require.True(t, ran.IsError)
	require.Contains(t, shown, "no control with id missing")
	require.Contains(t, shown, "the last lines of "+filepath.Join(outDir, "run.log")+":\n")
}

func renderPageRefusesAnUnknownAudience(t *testing.T) {
	session, folder := connect(t)

	rendered := callTool(t, session, "render_page", pageRender{Page: filepath.Join(folder, "page.yaml"), Audience: "nobody",
		Out: filepath.Join(folder, "out")})

	shown := texts(rendered)
	require.True(t, rendered.IsError)
	require.Contains(t, shown, `-audience is "nobody", want engineer, guide or overview`)
}

func startDriverReturnsTheWebDriversLineWithItsBrowser(t *testing.T) {
	session, folder := connect(t)
	testBinary, err := os.Executable()
	require.NoError(t, err)

	started := callTool(t, session, "start_driver", driverStart{Driver: "web", Kind: WebDriver, Browser: "firefox",
		Folder: folder})

	shown := texts(started)
	require.False(t, started.IsError, shown)
	wantLine := fmt.Sprintf("drivers:\n    web:\n        - %s\n        - --browser\n        - firefox\n", testBinary)
	require.Contains(t, shown, wantLine)
}

func startDriverRefusesARelativeFolder(t *testing.T) {
	session, _ := connect(t)

	started := callTool(t, session, "start_driver", driverStart{Driver: "windows", Kind: WindowsDriver, Folder: "stories"})

	shown := texts(started)
	require.True(t, started.IsError)
	require.Contains(t, shown, `folder "stories" is not an absolute path`)
}

func launchThatWorkedReturnsItsLaunchStep(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	launched := callTool(t, session, "launch", launchInput{Driver: "windows", Program: "notepad.exe",
		Arguments: []string{"list.txt"}})

	shown := texts(launched)
	require.False(t, launched.IsError, shown)
	require.Contains(t, shown, "    - launch:\n        program: notepad.exe\n        arguments:\n            - list.txt\n")
}

func guideNamesTheExamplesFolder(t *testing.T) {
	examplesDir := t.TempDir()
	session, _ := connectTo(t, DriverCommands{}, examplesDir)

	guide := callTool(t, session, "guide", guideInput{})

	shown := texts(guide)
	require.False(t, guide.IsError, shown)
	require.Contains(t, shown, "Read the storytime examples first. They are the folders in `"+examplesDir+"`, one per example.")
	require.NotContains(t, shown, examplesMarker)
}

func guideSaysTheExamplesFolderIsMissing(t *testing.T) {
	examplesDir := filepath.Join(t.TempDir(), "examples")
	session, _ := connectTo(t, DriverCommands{}, examplesDir)

	guide := callTool(t, session, "guide", guideInput{})

	shown := texts(guide)
	require.False(t, guide.IsError, shown)
	require.Contains(t, shown, "Their folder, `"+examplesDir+"`, is missing, so go on without them.")
	require.Contains(t, shown, "## Checklist")
}

func stopDriverNamesTheWindowsItClosed(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)

	stopped := callTool(t, session, "stop_driver", driverStop{Driver: "windows"})

	shown := texts(stopped)
	require.False(t, stopped.IsError, shown)
	require.Equal(t, "Stopped.\n"+`closed "Untitled - Notepad"`, shown)
}

func runStoryClosesWhatExploringOpened(t *testing.T) {
	session, folder := connect(t)
	startWindowsDriver(t, session, folder)
	storyPath := writeStory(t, folder, "  - do: [{shot: {window: Notepad}}]\n    caption: Sam opens Notepad.\n")

	ran := callTool(t, session, "run_story", storyRun{Story: storyPath, Out: filepath.Join(folder, "out")})
	clicked := callTool(t, session, "click", controlInput{Driver: "windows", Window: "Notepad", Name: "File"})

	shown := texts(ran)
	require.False(t, ran.IsError, shown)
	require.Contains(t, shown, "the explore drivers closed what exploring opened:\n"+`windows: closed "Untitled - Notepad"`)
	clickedShown := texts(clicked)
	require.True(t, clicked.IsError)
	require.Contains(t, clickedShown, `no driver named "windows" runs`)
}
