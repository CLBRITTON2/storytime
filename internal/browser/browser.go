// Package browser starts the headless browser that prints pages and shoots web steps.
package browser

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/chromedp/chromedp"
)

// localState is written into each new profile. Edge and Chrome on Windows test a new profile's account for a blank
// password by logging it on with an empty one, a failed logon (Security event 4625) that counts toward a lockout
// policy, and skip the test while os_password_last_changed is not older than the account's password.
const localState = `{"password_manager":{"os_password_blank":false,"os_password_last_changed":"9223372036854775807"}}`

// NewAllocator seeds the profile on Windows only: ModifyCmdFunc replaces chromedp's default command setup, which is
// empty on Windows and on Linux kills the browser when storytime exits.
func NewAllocator(extraOptions []chromedp.ExecAllocatorOption) (context.Context, context.CancelFunc) {
	options := append(chromedp.DefaultExecAllocatorOptions[:], extraOptions...)
	if runtime.GOOS == "windows" {
		options = append(options, chromedp.ModifyCmdFunc(writeLocalState))
	}
	return chromedp.NewExecAllocator(context.Background(), options...)
}

// writeLocalState puts its error in cmd.Err, which Start returns, since chromedp's ModifyCmdFunc returns nothing.
func writeLocalState(cmd *exec.Cmd) {
	if cmd.Err != nil {
		return
	}
	for _, argument := range cmd.Args {
		profile, isProfile := strings.CutPrefix(argument, "--user-data-dir=")
		if !isProfile {
			continue
		}
		if err := os.WriteFile(filepath.Join(profile, "Local State"), []byte(localState), 0o644); err != nil {
			cmd.Err = fmt.Errorf("write Local State into the browser profile %s: %w", profile, err)
		}
		return
	}
	cmd.Err = fmt.Errorf("the browser command %q has no --user-data-dir, so its profile gets no Local State", cmd.Args)
}
