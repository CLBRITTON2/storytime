package cli

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRender(t *testing.T) {
	t.Run("overviewShowsOnlyShotsNumberedWithoutGaps", overviewShowsOnlyShotsNumberedWithoutGaps)
	t.Run("engineerShowsEveryStep", engineerShowsEveryStep)
	t.Run("unknownAudienceIsRejected", unknownAudienceIsRejected)
	t.Run("missingOutIsRejected", missingOutIsRejected)
	t.Run("missingSubcommandIsRejected", missingSubcommandIsRejected)
	t.Run("unexpectedArgumentIsRejected", unexpectedArgumentIsRejected)
}

func writePage(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, shotName := range []string{"first.png", "second.png"} {
		shotFile, err := os.Create(filepath.Join(dir, shotName))
		require.NoError(t, err)
		shot := image.NewRGBA(image.Rect(0, 0, 300, 400))
		err = png.Encode(shotFile, shot)
		require.NoError(t, err)
		err = shotFile.Close()
		require.NoError(t, err)
	}
	storyYAML := `
title: Alice adds a proxy
who: Alice's office has a proxy at ` + "`127.0.0.1:3161`" + `.
steps:
  - shot: first.png
    caption: She saves the proxy.
  - log: Proxy log, 127.0.0.1:3161
    lines:
      - {time: "16:19:40", text: "controller: no login", mark: failed}
      - {time: "16:19:41", text: "controller: allowed", mark: ok}
    caption: The proxy log shows the controller.
  - browser: second.png
    url: http://hello.ziti
    caption: The page loads.
  - command: tunnel status
    output: "proxy: http://127.0.0.1:3161"
under:
  text: Each new connection goes through the proxy.
`
	storyPath := filepath.Join(dir, "alice.yaml")
	err := os.WriteFile(storyPath, []byte(storyYAML), 0o644)
	require.NoError(t, err)
	pagePath := filepath.Join(dir, "page.yaml")
	pageYAML := "title: Proxy stories\nsummary: Summary.\ntested: Tested.\nstories: [alice.yaml]\n"
	err = os.WriteFile(pagePath, []byte(pageYAML), 0o644)
	require.NoError(t, err)
	return pagePath
}

func renderPage(t *testing.T, audience string) string {
	t.Helper()
	pagePath := writePage(t)
	outDir := t.TempDir()
	err := Run([]string{"render", "-page", pagePath, "-audience", audience, "-out", outDir})
	require.NoError(t, err)
	return outDir
}

func overviewShowsOnlyShotsNumberedWithoutGaps(t *testing.T) {
	outDir := renderPage(t, "overview")
	content, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	require.NoError(t, err)
	page := string(content)
	numbers := regexp.MustCompile(`<b>(\d+)\.</b>`).FindAllStringSubmatch(page, -1)
	require.Len(t, numbers, 2)
	require.Equal(t, "1", numbers[0][1])
	require.Equal(t, "2", numbers[1][1])
	require.Contains(t, page, `<b>2.</b> The page loads.`)
	require.NotContains(t, page, "Proxy log")
	require.NotContains(t, page, "tunnel status")
	require.NotContains(t, page, "Underneath")
}

func engineerShowsEveryStep(t *testing.T) {
	outDir := renderPage(t, "engineer")
	content, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	require.NoError(t, err)
	page := string(content)
	require.Contains(t, page, `<div class="bar">Proxy log, 127.0.0.1:3161</div>`)
	require.Contains(t, page, `<span class="time">16:19:40</span><span class="failed">controller: no login</span>`)
	require.Contains(t, page, `<span class="time">16:19:41</span><span class="ok">controller: allowed</span>`)
	require.Contains(t, page, `<b>2.</b> The proxy log shows the controller.`)
	require.Contains(t, page, `<div class="browser"><div class="addr">http://hello.ziti</div><img`)
	require.Contains(t, page, `<div class="bar">tunnel status</div>`)
	require.Contains(t, page, `<li><span>proxy: http://127.0.0.1:3161</span>`)
	require.Contains(t, page, `<b>4.</b> </figcaption>`)
	require.Contains(t, page, "<b>Underneath</b>Each new connection goes through the proxy.")
	require.Contains(t, page, "Alice&#39;s office has a proxy at <code>127.0.0.1:3161</code>.")
	pdf, err := os.ReadFile(filepath.Join(outDir, "stories.pdf"))
	require.NoError(t, err)
	pages := regexp.MustCompile(`/Type /Page\b`).FindAll(pdf, -1)
	require.Len(t, pages, 1)
}

func unknownAudienceIsRejected(t *testing.T) {
	pagePath := writePage(t)
	outDir := t.TempDir()
	err := Run([]string{"render", "-page", pagePath, "-audience", "everyone", "-out", outDir})
	require.ErrorContains(t, err, `-audience is "everyone", want engineer or overview`)
}

func missingOutIsRejected(t *testing.T) {
	pagePath := writePage(t)
	err := Run([]string{"render", "-page", pagePath, "-audience", "engineer"})
	require.ErrorContains(t, err, "-page and -out are required")
}

func TestRun(t *testing.T) {
	t.Run("missingStoryIsRejected", missingStoryIsRejected)
}

func missingStoryIsRejected(t *testing.T) {
	err := Run([]string{"run", "-out", t.TempDir()})
	require.ErrorContains(t, err, "-story and -out are required")
}

func missingSubcommandIsRejected(t *testing.T) {
	pagePath := writePage(t)
	err := Run([]string{"-page", pagePath})
	require.ErrorContains(t, err, "storytime run -story")
	require.ErrorContains(t, err, "storytime render -page")
}

func unexpectedArgumentIsRejected(t *testing.T) {
	pagePath := writePage(t)
	outDir := t.TempDir()
	err := Run([]string{"render", "-page", pagePath, "-audience", "engineer", "-out", outDir, "extra"})
	require.ErrorContains(t, err, `unexpected arguments ["extra"]`)
}
