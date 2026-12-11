//go:build windows

package mcpserver

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// TestRunStoryClosesWhatExploringOpened drives the built Windows driver and Notepad on the screen. It runs only in the
// screen's session, since a story's setup in another session cannot see Notepad's window.
func TestRunStoryClosesWhatExploringOpened(t *testing.T) {
	driverPath, err := filepath.Abs(filepath.Join("..", "..", "drivers", "windows", "bin", "driver.exe"))
	require.NoError(t, err)
	if _, err := os.Stat(driverPath); err != nil {
		t.Skipf("the Windows driver is not built at %s: %v", driverPath, err)
	}
	notepadWindowCheck := "Get-Process | Where-Object { $_.Name -eq 'Notepad' -and $_.MainWindowTitle }"
	var ownSession uint32
	require.NoError(t, windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &ownSession))
	if ownSession != windows.WTSGetActiveConsoleSessionId() {
		t.Skipf("session %d is not on the screen: run it from the screen's session", ownSession)
	}
	open, err := exec.Command("pwsh", "-NoProfile", "-Command", notepadWindowCheck).Output()
	require.NoError(t, err)
	require.Empty(t, string(open), "close every Notepad window before this test")
	session, folder := connectTo(t, DriverCommands{WindowsDriver: {driverPath}}, t.TempDir())
	// Registered after the folders, so it runs before their removal: Notepad keeps the story's folder open.
	t.Cleanup(func() {
		stopped, err := exec.Command("pwsh", "-NoProfile", "-Command", notepadWindowCheck+" | Stop-Process").CombinedOutput()
		require.NoError(t, err, string(stopped))
	})
	storyPath := filepath.Join(folder, "clean.yaml")
	content := "title: Notepad is closed\nwho: Sam\nshell: [pwsh, -NoProfile, -NonInteractive, -Command]\nsetup:\n" +
		"  - if (" + notepadWindowCheck + ") { throw 'a Notepad window is open' }\n" +
		"steps:\n  - do: [{command: \"'clean'\"}]\n    expect: clean\n"
	require.NoError(t, os.WriteFile(storyPath, []byte(content), 0o644))
	startWindowsDriver(t, session, folder)
	launched := callTool(t, session, "launch", launchInput{Driver: "windows", Program: "notepad.exe"})
	require.False(t, launched.IsError, texts(launched))
	shot := callTool(t, session, "shot", shotInput{Driver: "windows", Window: "Notepad"})
	require.False(t, shot.IsError, texts(shot))

	ran := callTool(t, session, "run_story", storyRun{Story: storyPath, Out: filepath.Join(folder, "out")})

	shown := texts(ran)
	require.False(t, ran.IsError, shown)
	require.Regexp(t, `closed ".*Notepad"`, shown)
}
