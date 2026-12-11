package cli

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRender(t *testing.T) {
	t.Run("overviewShowsOnlyShotsNumberedWithoutGaps", overviewShowsOnlyShotsNumberedWithoutGaps)
	t.Run("engineerShowsEveryStep", engineerShowsEveryStep)
	t.Run("guideShowsShotsAndGuideSteps", guideShowsShotsAndGuideSteps)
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
  - shot: first.png
    caption: She lets the office reach the proxy.
    audience: guide
under:
  text: Each new connection goes through the proxy.
video: out/run.webm
`
	err := os.MkdirAll(filepath.Join(dir, "out"), 0o755)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(dir, "out", "run.webm"), []byte("webm"), 0o644)
	require.NoError(t, err)
	storyPath := filepath.Join(dir, "alice.yaml")
	err = os.WriteFile(storyPath, []byte(storyYAML), 0o644)
	require.NoError(t, err)
	pagePath := filepath.Join(dir, "page.yaml")
	pageYAML := "title: Proxy stories\nsummary: Summary.\ntested: Tested.\nstories: [alice.yaml]\n"
	err = os.WriteFile(pagePath, []byte(pageYAML), 0o644)
	require.NoError(t, err)
	return pagePath
}

func requireVideoNextToPage(t *testing.T, outDir string, page string) {
	t.Helper()
	require.Contains(t, page, `<figure class="video"><b>Video</b><div class="window">
      <video src="alice.webm" controls muted playsinline preload="metadata"></video></div></figure>`)
	video, err := os.ReadFile(filepath.Join(outDir, "alice.webm"))
	require.NoError(t, err)
	require.Equal(t, "webm", string(video))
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
	numbers := regexp.MustCompile(`<b class="num">(\d+)</b>`).FindAllStringSubmatch(page, -1)
	require.Len(t, numbers, 2)
	require.Equal(t, "1", numbers[0][1])
	require.Equal(t, "2", numbers[1][1])
	require.Contains(t, page, `<b class="num">2</b>The page loads.`)
	require.NotContains(t, page, "Proxy log")
	require.NotContains(t, page, "tunnel status")
	require.NotContains(t, page, "Underneath")
	require.NotContains(t, page, "She lets the office reach the proxy.")
	requireVideoNextToPage(t, outDir, page)
}

func guideShowsShotsAndGuideSteps(t *testing.T) {
	outDir := renderPage(t, "guide")
	content, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	require.NoError(t, err)
	page := string(content)
	require.Contains(t, page, `<b class="num">2</b>The page loads.`)
	require.Contains(t, page, `<b class="num">3</b>She lets the office reach the proxy.`)
	require.NotContains(t, page, "Proxy log")
	require.NotContains(t, page, "tunnel status")
	require.NotContains(t, page, "Underneath")
	requireVideoNextToPage(t, outDir, page)
}

func engineerShowsEveryStep(t *testing.T) {
	outDir := renderPage(t, "engineer")
	content, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	require.NoError(t, err)
	page := string(content)
	require.Contains(t, page, `<div class="bar"><span>Proxy log, 127.0.0.1:3161</span><label class="verbose">`)
	require.Contains(t, page, `<span class="time">16:19:40</span><span class="failed">controller: no login</span>`)
	require.Contains(t, page, `<span class="time">16:19:41</span><span class="ok">controller: allowed</span>`)
	require.Contains(t, page, `<b class="num">2</b>The proxy log shows the controller.`)
	require.Regexp(t, `<div class="browser"><div class="bar">\s*(<svg .*</svg>\s*){3}<span class="addr">http://hello.ziti</span></div><img`,
		page)
	require.Contains(t, page, `<div class="bar"><span>tunnel status</span></div>`)
	require.Contains(t, page, `<li class="plain"><span>proxy: http://127.0.0.1:3161</span>`)
	require.Contains(t, page, `<b class="num">4</b></figcaption>`)
	require.Contains(t, page, `<b class="num">5</b>She lets the office reach the proxy.`)
	require.Contains(t, page, "<b>Underneath</b>Each new connection goes through the proxy.")
	requireVideoNextToPage(t, outDir, page)
	lastStep := strings.Index(page, "She lets the office reach the proxy.")
	video := strings.Index(page, `<figure class="video">`)
	underneath := strings.Index(page, "<b>Underneath</b>")
	require.Less(t, lastStep, video)
	require.Less(t, video, underneath)
	require.Contains(t, page, "Alice&#39;s office has a proxy at <code>127.0.0.1:3161</code>.")
	pdf, err := os.ReadFile(filepath.Join(outDir, "stories.pdf"))
	require.NoError(t, err)
	pages := regexp.MustCompile(`/Type /Page\b`).FindAll(pdf, -1)
	require.Len(t, pages, 1)
	pngFile, err := os.Open(filepath.Join(outDir, "page.png"))
	require.NoError(t, err)
	defer pngFile.Close()
	shot, err := png.DecodeConfig(pngFile)
	require.NoError(t, err)
	require.Equal(t, 1100, shot.Width)
}

func unknownAudienceIsRejected(t *testing.T) {
	pagePath := writePage(t)
	outDir := t.TempDir()
	err := Run([]string{"render", "-page", pagePath, "-audience", "everyone", "-out", outDir})
	require.ErrorContains(t, err, `-audience is "everyone", want engineer, guide or overview`)
}

func missingOutIsRejected(t *testing.T) {
	pagePath := writePage(t)
	err := Run([]string{"render", "-page", pagePath, "-audience", "engineer"})
	require.ErrorContains(t, err, "-page and -out are required")
}

func TestRun(t *testing.T) {
	t.Run("missingStoryIsRejected", missingStoryIsRejected)
	t.Run("videoWithNoFfmpegOnThePathFailsBeforeReadingTheStory", videoWithNoFfmpegOnThePathFailsBeforeReadingTheStory)
}

func videoWithNoFfmpegOnThePathFailsBeforeReadingTheStory(t *testing.T) {
	t.Setenv("PATH", "")

	err := Run([]string{"run", "-story", filepath.Join(t.TempDir(), "missing.yaml"), "-out", t.TempDir(), "-video"})

	require.EqualError(t, err, "-video needs ffmpeg on the PATH: winget install Gyan.FFmpeg")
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
