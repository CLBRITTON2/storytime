package render

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/CLBRITTON2/storytime/internal/story"
)

// RenderPage writes the page file's stories for audience to outDir as index.html, stories.pdf and page.png, and copies
// each story's video next to them.
func RenderPage(pagePath string, audience story.Audience, outDir string) error {
	knownAudience := audience == story.Engineer || audience == story.Guide || audience == story.Overview
	if !knownAudience {
		return fmt.Errorf("-audience is %q, want %s, %s or %s", audience, story.Engineer, story.Guide, story.Overview)
	}
	page, err := story.LoadPage(pagePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	for _, pageStory := range page.Stories {
		if pageStory.Video == "" {
			continue
		}
		content, err := os.ReadFile(pageStory.Video)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(outDir, VideoFileName(pageStory)), content, 0o644); err != nil {
			return err
		}
	}
	htmlPath := filepath.Join(outDir, "index.html")
	if err := WriteHTML(page, audience, htmlPath); err != nil {
		return err
	}
	return PrintPDFAndShootPNG(htmlPath, filepath.Join(outDir, "stories.pdf"), filepath.Join(outDir, "page.png"))
}
