package run

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// inConsoleSession tells whether storytime runs in the session shown on the screen, the only one gdigrab can record.
func inConsoleSession() (bool, error) {
	var session uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); err != nil {
		return false, fmt.Errorf("read the session of process %d: %w", os.Getpid(), err)
	}
	return session == windows.WTSGetActiveConsoleSessionId(), nil
}
