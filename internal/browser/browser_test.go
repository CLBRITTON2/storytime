package browser

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWriteLocalStateWritesIntoTheProfileFolder(t *testing.T) {
	profile := t.TempDir()
	cmd := exec.Command(os.Args[0], "--headless", "--user-data-dir="+profile, "about:blank")

	writeLocalState(cmd)

	require.NoError(t, cmd.Err)
	written, err := os.ReadFile(filepath.Join(profile, "Local State"))
	require.NoError(t, err)
	require.JSONEq(t, localState, string(written))
}

func TestWriteLocalStateFailsTheCommandWithNoProfile(t *testing.T) {
	cmd := exec.Command(os.Args[0], "--headless", "about:blank")

	writeLocalState(cmd)

	require.ErrorContains(t, cmd.Err, "has no --user-data-dir")
	require.ErrorContains(t, cmd.Start(), "has no --user-data-dir")
}
