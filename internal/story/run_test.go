package story

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadRunStory(t *testing.T) {
	t.Run("shotBeforeLastActionFailsNamingStep", shotBeforeLastActionFailsNamingStep)
	t.Run("clickWithoutDriverFailsNamingStep", clickWithoutDriverFailsNamingStep)
	t.Run("clickInStepNamingNoneOfTwoDriversFailsNamingStep", clickInStepNamingNoneOfTwoDriversFailsNamingStep)
	t.Run("stepNamingUnknownDriverFailsNamingStep", stepNamingUnknownDriverFailsNamingStep)
	t.Run("controlWithIDAndNameFailsNamingStep", controlWithIDAndNameFailsNamingStep)
	t.Run("stepEndingInClickFailsNamingStep", stepEndingInClickFailsNamingStep)
	t.Run("commandWithoutShellFails", commandWithoutShellFails)
	t.Run("pickWithoutItemFailsNamingStep", pickWithoutItemFailsNamingStep)
	t.Run("cropOfZeroWidthFailsNamingStep", cropOfZeroWidthFailsNamingStep)
	t.Run("shotHeightOtherThanWindowFailsNamingStep", shotHeightOtherThanWindowFailsNamingStep)
	t.Run("shotWithRestTrueFailsNamingStep", shotWithRestTrueFailsNamingStep)
	t.Run("browseWithoutSizeFailsNamingStep", browseWithoutSizeFailsNamingStep)
	t.Run("logWithoutMatchFailsNamingStep", logWithoutMatchFailsNamingStep)
	t.Run("invalidLogPatternFailsNamingStep", invalidLogPatternFailsNamingStep)
	t.Run("unknownAudienceFailsNamingStep", unknownAudienceFailsNamingStep)
	t.Run("pickWithNeitherIDNorNameLoads", pickWithNeitherIDNorNameLoads)
	t.Run("shotWithRestFalseSendsRestFalse", shotWithRestFalseSendsRestFalse)
	t.Run("shotWithoutRestSendsRestNull", shotWithoutRestSendsRestNull)
	t.Run("consoleWithoutUserFailsNamingStep", consoleWithoutUserFailsNamingStep)
	t.Run("openWithoutURLFailsNamingStep", openWithoutURLFailsNamingStep)
	t.Run("downloadWithoutPathFailsNamingStep", downloadWithoutPathFailsNamingStep)
	t.Run("launchWithoutProgramFailsNamingStep", launchWithoutProgramFailsNamingStep)
	t.Run("useRunsNamedActionsWithValuesFilledIn", useRunsNamedActionsWithValuesFilledIn)
	t.Run("useWithVideoFalseLeavesEachOfItsActionsOutOfVideo", useWithVideoFalseLeavesEachOfItsActionsOutOfVideo)
	t.Run("useFillsPlaceholderWithNumberAsNumber", useFillsPlaceholderWithNumberAsNumber)
	t.Run("useOfUnknownNameFailsNamingStep", useOfUnknownNameFailsNamingStep)
	t.Run("useWithAnotherActionFailsNamingStep", useWithAnotherActionFailsNamingStep)
	t.Run("useWithValueTheActionLacksFailsNamingStep", useWithValueTheActionLacksFailsNamingStep)
	t.Run("useLeavingPlaceholderFailsNamingStep", useLeavingPlaceholderFailsNamingStep)
	t.Run("namedActionUsingAnotherFailsNamingStep", namedActionUsingAnotherFailsNamingStep)
	t.Run("typeWithTextAndFromFailsNamingStep", typeWithTextAndFromFailsNamingStep)
	t.Run("typeWithNeitherTextNorFromFailsNamingStep", typeWithNeitherTextNorFromFailsNamingStep)
}

func writeRunStory(t *testing.T, storyYAML string) string {
	t.Helper()
	storyPath := filepath.Join(t.TempDir(), "story.yaml")
	err := os.WriteFile(storyPath, []byte(storyYAML), 0o644)
	require.NoError(t, err)
	return storyPath
}

func shotBeforeLastActionFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{shot: {window: App}}, {shot: {window: App}}]
    caption: Sam looks.
  - do: [{shot: {window: App}}, {click: {window: App, id: go}}, {shot: {window: App}}]
    caption: Sam looks twice.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Contains(t, stepErr.Problem, "action 1: shot comes before the last action")
}

func clickWithoutDriverFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
shell: [sh, -c]
steps:
  - do: [{command: echo hi}]
  - do: [{click: {window: App, id: go}}, {command: echo hi}]
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 2)
	require.Equal(t, "action 1: click needs a driver, and the story names none", stepErr.Problem)
}

func clickInStepNamingNoneOfTwoDriversFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {web: [web-driver], app: [app-driver]}
steps:
  - driver: web
    do: [{open: {url: 'http://hello'}}, {shot: {window: Hello}}]
    caption: Sam opens the page.
  - do: [{click: {window: App, id: go}}, {shot: {window: App}}]
    caption: Sam clicks Go.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 2)
	require.Equal(t, "action 1: click needs a driver, and the step names none of the story's 2 drivers", stepErr.Problem)
}

func stepNamingUnknownDriverFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [app-driver]}
steps:
  - driver: web
    do: [{shot: {window: App}}]
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `driver "web" is not one of the story's drivers`, stepErr.Problem)
}

func controlWithIDAndNameFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{click: {window: App, id: go, name: Go}}, {shot: {window: App}}]
    caption: Sam clicks Go.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Contains(t, stepErr.Problem, "set exactly one")
}

func stepEndingInClickFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{click: {window: App, id: go}}]
    caption: Sam clicks Go.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, "the last action is click, and a step ends in shot, browse, log or command", stepErr.Problem)
}

func commandWithoutShellFails(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
teardown: [echo bye]
steps:
  - do: [{command: echo hi}]
`)

	_, err := LoadRunStory(storyPath)

	require.ErrorContains(t, err, "setup, teardown, command and type's from run through shell, and the story sets none")
}

func pickWithoutItemFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{pick: {window: App, id: size}}, {shot: {window: App}}]
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: pick has no item`, stepErr.Problem)
}

func cropOfZeroWidthFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{shot: {window: App, crop: {x: 0, y: 0, width: 0, height: 10}}}]
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: shot crop is 0 by 10, and both must be above 0`, stepErr.Problem)
}

func shotHeightOtherThanWindowFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{shot: {window: App, height: page}}]
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: shot height is "page", and the one height a shot takes is "window"`, stepErr.Problem)
}

func shotWithRestTrueFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{shot: {window: App, rest: true}}]
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: shot rest is true, and the one rest a shot takes is false`, stepErr.Problem)
}

func browseWithoutSizeFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
steps:
  - do: [{browse: {url: 'http://hello'}}]
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: browse needs url, and width and height above 0`, stepErr.Problem)
}

func logWithoutMatchFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
steps:
  - do: [{log: {file: app.log, name: App log}}]
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: log needs file, name and match`, stepErr.Problem)
}

func invalidLogPatternFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
steps:
  - do: [{log: {file: app.log, name: App log, match: '('}}]
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, "action 1: log pattern \"(\": error parsing regexp: missing closing ): `(`", stepErr.Problem)
}

func unknownAudienceFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{shot: {window: App}}]
    audience: everyone
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `audience "everyone" is not engineer, guide or overview`, stepErr.Problem)
}

// writeActionsFile writes actions.yaml next to the story file at storyPath.
func writeActionsFile(t *testing.T, storyPath string, actionsYAML string) {
	t.Helper()
	actionsPath := filepath.Join(filepath.Dir(storyPath), "actions.yaml")
	err := os.WriteFile(actionsPath, []byte(actionsYAML), 0o644)
	require.NoError(t, err)
}

func pickWithNeitherIDNorNameLoads(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{pick: {window: App, item: Manual}}, {shot: {window: App}}]
    caption: Sam picks Manual.
`)

	_, err := LoadRunStory(storyPath)

	require.NoError(t, err)
}

func shotWithRestFalseSendsRestFalse(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{shot: {window: App, rest: false}}]
    caption: Sam looks.
`)

	loaded, err := LoadRunStory(storyPath)

	require.NoError(t, err)
	encoded, err := json.Marshal(loaded.Steps[0].Do[0].Shot)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"rest":false`)
}

func shotWithoutRestSendsRestNull(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{shot: {window: App}}]
    caption: Sam looks.
`)

	loaded, err := LoadRunStory(storyPath)

	require.NoError(t, err)
	encoded, err := json.Marshal(loaded.Steps[0].Do[0].Shot)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"rest":null`)
}

func consoleWithoutUserFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{console: {}}, {shot: {window: App}}]
    caption: Sam looks.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, "action 1: console has no user", stepErr.Problem)
}

func openWithoutURLFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {web: [driver]}
steps:
  - do: [{open: {}}, {shot: {window: Hello}}]
    caption: Sam opens the page.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, "action 1: open has no url", stepErr.Problem)
}

func downloadWithoutPathFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {web: [driver]}
steps:
  - do: [{download: {window: Hello, name: Get}}, {shot: {window: Hello}}]
    caption: Sam downloads the file.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, "action 1: download has no path", stepErr.Problem)
}

func launchWithoutProgramFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{launch: {arguments: [list.txt]}}, {shot: {window: Notepad}}]
    caption: Sam opens the list.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, "action 1: launch has no program", stepErr.Problem)
}

func useRunsNamedActionsWithValuesFilledIn(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
actions: actions.yaml
steps:
  - do: [{use: {name: pick-mode, with: {mode: Manual}}}, {shot: {window: App}}]
    caption: Sam picks Manual.
`)
	writeActionsFile(t, storyPath, `pick-mode:
  - click: {window: App, name: Edit}
  - pick: {window: App, item: '${mode}'}
`)

	loaded, err := LoadRunStory(storyPath)
	require.NoError(t, err)

	wantActions := []Action{
		{Click: &Control{Window: "App", Name: "Edit"}},
		{Pick: &PickedItem{Control: Control{Window: "App"}, Item: "Manual"}},
		{Shot: &WindowShot{Window: "App"}},
	}
	require.Equal(t, wantActions, loaded.Steps[0].Do)
}

func useWithVideoFalseLeavesEachOfItsActionsOutOfVideo(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
actions: actions.yaml
steps:
  - do: [{use: {name: sign-in, video: false}}, {shot: {window: App}}]
    caption: Sam signs in.
`)
	writeActionsFile(t, storyPath, `sign-in:
  - type: {window: App, name: Password, text: hunter2}
  - click: {window: App, name: Sign in}
`)

	loaded, err := LoadRunStory(storyPath)
	require.NoError(t, err)

	wantActions := []Action{
		{Type: &TypedText{Control: Control{Window: "App", Name: "Password"}, Text: "hunter2"}, LeftOutOfVideo: true},
		{Click: &Control{Window: "App", Name: "Sign in"}, LeftOutOfVideo: true},
		{Shot: &WindowShot{Window: "App"}},
	}
	require.Equal(t, wantActions, loaded.Steps[0].Do)
}

func useFillsPlaceholderWithNumberAsNumber(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
actions: actions.yaml
steps:
  - do: [{use: {name: open-page, with: {width: "640"}}}]
    caption: Sam opens the page.
`)
	writeActionsFile(t, storyPath, `open-page:
  - browse: {url: 'http://hello', width: '${width}', height: 260}
`)

	loaded, err := LoadRunStory(storyPath)
	require.NoError(t, err)

	gotWidth := loaded.Steps[0].Do[0].Browse.Width
	require.Equal(t, int64(640), gotWidth)
}

func useOfUnknownNameFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
actions: actions.yaml
steps:
  - do: [{shot: {window: App}}]
    caption: Sam looks.
  - do: [{use: {name: restart}}, {shot: {window: App}}]
    caption: Sam looks again.
`)
	writeActionsFile(t, storyPath, `pick-mode:
  - pick: {window: App, item: Manual}
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 2)
	require.Equal(t, `action 1: use "restart": the story's actions file has no action of that name`, stepErr.Problem)
}

func useWithAnotherActionFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
actions: actions.yaml
steps:
  - do: [{use: {name: pick-mode}, shot: {window: App}}]
    caption: Sam looks.
`)
	writeActionsFile(t, storyPath, `pick-mode:
  - pick: {window: App, item: Manual}
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, "action 1: "+oneActionProblem, stepErr.Problem)
}

func useWithValueTheActionLacksFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
actions: actions.yaml
steps:
  - do: [{use: {name: pick-mode, with: {mode: Manual}}}, {shot: {window: App}}]
    caption: Sam looks.
`)
	writeActionsFile(t, storyPath, `pick-mode:
  - pick: {window: App, item: Manual}
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: use "pick-mode": with sets mode, and the action has no ${mode}`, stepErr.Problem)
}

func useLeavingPlaceholderFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
actions: actions.yaml
steps:
  - do: [{use: {name: pick-mode}}, {shot: {window: App}}]
    caption: Sam looks.
`)
	writeActionsFile(t, storyPath, `pick-mode:
  - pick: {window: App, item: '${mode}'}
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: use "pick-mode": with sets no value for ${mode}`, stepErr.Problem)
}

func namedActionUsingAnotherFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
actions: actions.yaml
steps:
  - do: [{use: {name: open-editor}}, {shot: {window: App}}]
    caption: Sam looks.
`)
	writeActionsFile(t, storyPath, `open-editor:
  - use: {name: open-menu}
open-menu:
  - click: {window: App, name: Menu}
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: use "open-editor": it uses "open-menu", and a named action cannot use another`, stepErr.Problem)
}

func typeWithTextAndFromFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
shell: [sh, -c]
drivers: {app: [driver]}
steps:
  - do: [{type: {window: App, id: code, text: "123456", from: ./totp.ps1}}, {shot: {window: App}}]
    caption: Sam types the code.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: type into window "App" sets text "123456" and from "./totp.ps1", set exactly one`, stepErr.Problem)
}

func typeWithNeitherTextNorFromFailsNamingStep(t *testing.T) {
	storyPath := writeRunStory(t, `title: T
who: W
drivers: {app: [driver]}
steps:
  - do: [{type: {window: App, id: code}}, {shot: {window: App}}]
    caption: Sam types the code.
`)

	_, err := LoadRunStory(storyPath)

	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `action 1: type into window "App" sets text "" and from "", set exactly one`, stepErr.Problem)
}
