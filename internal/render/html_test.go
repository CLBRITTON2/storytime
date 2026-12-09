package render

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CLBRITTON2/storytime/internal/story"
	"github.com/stretchr/testify/require"
)

func TestWriteHTML(t *testing.T) {
	t.Run("blankLineInSummaryStartsParagraph", blankLineInSummaryStartsParagraph)
}

func blankLineInSummaryStartsParagraph(t *testing.T) {
	page := story.Page{Title: "A page", Summary: "First part.\n\nSecond part.", Tested: "Tested."}
	htmlPath := filepath.Join(t.TempDir(), "index.html")
	err := WriteHTML(page, story.Engineer, htmlPath)
	require.NoError(t, err)
	content, err := os.ReadFile(htmlPath)
	require.NoError(t, err)
	shown := string(content)
	require.Contains(t, shown, "<p>First part.</p>\n    <p>Second part.</p>")
}
