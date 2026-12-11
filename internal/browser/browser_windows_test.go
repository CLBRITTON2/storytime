package browser

import (
	"fmt"
	"os/exec"
	"os/user"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

func TestNewProfileSendsNoFailedLogon(t *testing.T) {
	account, err := user.Current()
	require.NoError(t, err)
	_, accountName, _ := strings.Cut(account.Username, `\`)
	started := time.Now().UTC()

	allocatorContext, cancelAllocator := NewAllocator(nil)
	browserContext, cancelBrowser := chromedp.NewContext(allocatorContext)
	navigateErr := chromedp.Do(browserContext, chromedp.Navigate("about:blank"))
	// The browser tests the password about half a second after it starts.
	time.Sleep(3 * time.Second)
	cancelBrowser()
	cancelAllocator()
	require.NoError(t, navigateErr)

	query := fmt.Sprintf("*[System[EventID=4625 and TimeCreated[@SystemTime>='%s']] and "+
		"EventData[Data[@Name='TargetUserName']='%s']]", started.Format(time.RFC3339Nano), accountName)
	output, queryErr := exec.Command("wevtutil", "qe", "Security", "/q:"+query, "/f:xml").CombinedOutput()
	failedLogons := strings.TrimSpace(string(output))
	if strings.Contains(failedLogons, "Access is denied") {
		t.Skip("reading the Security log needs an elevated shell")
	}
	require.NoError(t, queryErr, failedLogons)
	require.Empty(t, failedLogons, "failed logons of %s since the browser started", accountName)
}
