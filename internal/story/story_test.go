package story

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadPage(t *testing.T) {
	t.Run("shotWithoutCaptionFailsNamingStep", shotWithoutCaptionFailsNamingStep)
	t.Run("logWithoutCaptionFailsNamingStep", logWithoutCaptionFailsNamingStep)
	t.Run("missingShotFileFailsNamingStep", missingShotFileFailsNamingStep)
	t.Run("captionOfThreeSentencesFailsNamingStep", captionOfThreeSentencesFailsNamingStep)
	t.Run("stepWithShotAndLogFailsNamingStep", stepWithShotAndLogFailsNamingStep)
	t.Run("unknownStepAudienceFailsNamingStep", unknownStepAudienceFailsNamingStep)
	t.Run("browserWithoutURLFailsNamingStep", browserWithoutURLFailsNamingStep)
	t.Run("urlOnNonBrowserStepFailsNamingStep", urlOnNonBrowserStepFailsNamingStep)
	t.Run("logLineWithUnknownMarkFailsNamingStep", logLineWithUnknownMarkFailsNamingStep)
	t.Run("misspelledStepKeyFailsNamingKey", misspelledStepKeyFailsNamingKey)
}

func TestCaptionSentences(t *testing.T) {
	t.Run("endsInsideCodeAreNotCounted", endsInsideCodeAreNotCounted)
}

func TestForAudience(t *testing.T) {
	t.Run("overviewKeepsOnlyShotAndBrowserSteps", overviewKeepsOnlyShotAndBrowserSteps)
	t.Run("engineerDropsOnlyOverviewSteps", engineerDropsOnlyOverviewSteps)
}

func writePage(t *testing.T, storyYAML string) string {
	t.Helper()
	dir := t.TempDir()
	pagePath := filepath.Join(dir, "page.yaml")
	files := map[string]string{
		pagePath:                         "title: A page\nsummary: Summary.\ntested: Tested.\nstories: [story.yaml]\n",
		filepath.Join(dir, "story.yaml"): storyYAML,
		filepath.Join(dir, "a.png"):      "not read",
		filepath.Join(dir, "b.png"):      "not read",
	}
	for path, content := range files {
		err := os.WriteFile(path, []byte(content), 0o644)
		require.NoError(t, err)
	}
	return pagePath
}

func requireErrorNamesStep(t *testing.T, err error, wantStep int) *StepError {
	t.Helper()
	var stepErr *StepError
	require.ErrorAs(t, err, &stepErr)
	require.Equal(t, wantStep, stepErr.StepNumber)
	storyFile := filepath.Base(stepErr.StoryPath)
	require.Equal(t, "story.yaml", storyFile)
	return stepErr
}

func misspelledStepKeyFailsNamingKey(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - shot: a.png
    captoin: She opens it.
`)
	_, err := LoadPage(pagePath)
	require.ErrorContains(t, err, "field captoin not found")
}

func shotWithoutCaptionFailsNamingStep(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - shot: a.png
    caption: She opens it.
  - shot: b.png
`)
	_, err := LoadPage(pagePath)
	stepErr := requireErrorNamesStep(t, err, 2)
	require.Contains(t, stepErr.Problem, `shot "b.png" has no caption`)
}

func logWithoutCaptionFailsNamingStep(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - log: Proxy log
    lines: [{text: allowed}]
`)
	_, err := LoadPage(pagePath)
	stepErr := requireErrorNamesStep(t, err, 1)
	require.Contains(t, stepErr.Problem, `log "Proxy log" has no caption`)
}

func missingShotFileFailsNamingStep(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - shot: a.png
    caption: She opens it.
  - shot: missing.png
    caption: She closes it.
`)
	_, err := LoadPage(pagePath)
	stepErr := requireErrorNamesStep(t, err, 2)
	require.Contains(t, stepErr.Problem, `shot "missing.png" cannot be read`)
}

func captionOfThreeSentencesFailsNamingStep(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - shot: a.png
    caption: She opens it. It loads. She is happy.
`)
	_, err := LoadPage(pagePath)
	stepErr := requireErrorNamesStep(t, err, 1)
	require.Contains(t, stepErr.Problem, "caption has 3 sentences")
}

func stepWithShotAndLogFailsNamingStep(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - shot: a.png
    log: Proxy log
    caption: She opens it.
`)
	_, err := LoadPage(pagePath)
	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, "set exactly one of shot, browser, log and command", stepErr.Problem)
}

func unknownStepAudienceFailsNamingStep(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - shot: a.png
    caption: She opens it.
    audience: everyone
`)
	_, err := LoadPage(pagePath)
	stepErr := requireErrorNamesStep(t, err, 1)
	require.Contains(t, stepErr.Problem, `audience "everyone" is not engineer or overview`)
}

func browserWithoutURLFailsNamingStep(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - browser: a.png
    caption: The page loads.
`)
	_, err := LoadPage(pagePath)
	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `browser "a.png" has no url`, stepErr.Problem)
}

func urlOnNonBrowserStepFailsNamingStep(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - shot: a.png
    url: http://hello.ziti
    caption: She opens it.
`)
	_, err := LoadPage(pagePath)
	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `url "http://hello.ziti" is only for a browser step`, stepErr.Problem)
}

func logLineWithUnknownMarkFailsNamingStep(t *testing.T) {
	pagePath := writePage(t, `
title: A story
who: Someone.
steps:
  - log: Proxy log
    lines: [{time: "08:00:00", text: allowed, mark: good}]
    caption: The log shows it.
`)
	_, err := LoadPage(pagePath)
	stepErr := requireErrorNamesStep(t, err, 1)
	require.Equal(t, `log line "allowed" has mark "good", a mark is ok or failed`, stepErr.Problem)
}

func endsInsideCodeAreNotCounted(t *testing.T) {
	sentences := captionSentences("She runs `ziti edge login. ziti edge list. done.` and it works. It loads.")
	require.Equal(t, 2, sentences)
}

func overviewKeepsOnlyShotAndBrowserSteps(t *testing.T) {
	full := Story{
		Steps: []Step{
			{Shot: "a.png", Caption: "First."},
			{Log: "Proxy log", Caption: "The log."},
			{Shot: "b.png", Caption: "Second."},
			{Command: "status", Output: "ok"},
			{Shot: "c.png", Caption: "For engineers.", Audience: Engineer},
			{Browser: "d.png", URL: "http://hello.ziti", Caption: "The page."},
		},
	}
	shown := full.ForAudience(Overview)
	require.Equal(t, []Step{full.Steps[0], full.Steps[2], full.Steps[5]}, shown.Steps)
}

func engineerDropsOnlyOverviewSteps(t *testing.T) {
	full := Story{
		Steps: []Step{
			{Shot: "a.png", Caption: "First."},
			{Log: "Proxy log", Caption: "The log."},
			{Shot: "b.png", Caption: "For an overview.", Audience: Overview},
			{Command: "status", Output: "ok"},
		},
		Under: &Under{Text: "How it works."},
	}
	shown := full.ForAudience(Engineer)
	require.Equal(t, []Step{full.Steps[0], full.Steps[1], full.Steps[3]}, shown.Steps)
	require.Equal(t, full.Under, shown.Under)
}
