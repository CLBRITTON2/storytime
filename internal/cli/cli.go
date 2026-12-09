package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CLBRITTON2/storytime/internal/render"
	"github.com/CLBRITTON2/storytime/internal/story"
)

const usage = "usage: storytime render -page <page.yaml> -audience <engineer|overview> -out <dir>"

func Run(args []string) error {
	if len(args) == 0 || args[0] != "render" {
		return fmt.Errorf("%s", usage)
	}
	flags := flag.NewFlagSet("storytime render", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), usage)
		flags.PrintDefaults()
	}
	pagePath := flags.String("page", "", "the page file, which lists the stories in order")
	audienceName := flags.String("audience", "", "engineer keeps every step, overview drops log and command steps and Underneath notes")
	outDir := flags.String("out", "", "the folder to write index.html and stories.pdf to")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %q, %s", flags.Args(), usage)
	}
	if *pagePath == "" || *outDir == "" {
		return fmt.Errorf("-page and -out are required, %s", usage)
	}
	audience := story.Audience(*audienceName)
	if audience != story.Engineer && audience != story.Overview {
		return fmt.Errorf("-audience is %q, want %s or %s", audience, story.Engineer, story.Overview)
	}
	page, err := story.LoadPage(*pagePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}
	htmlPath := filepath.Join(*outDir, "index.html")
	if err := render.WriteHTML(page, audience, htmlPath); err != nil {
		return err
	}
	return render.PrintPDF(htmlPath, filepath.Join(*outDir, "stories.pdf"))
}
