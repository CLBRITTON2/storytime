package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CLBRITTON2/storytime/internal/render"
	"github.com/CLBRITTON2/storytime/internal/run"
	"github.com/CLBRITTON2/storytime/internal/story"
)

const renderUsage = "storytime render -page <page.yaml> -audience <engineer|overview> -out <dir>"

const runUsage = "storytime run -story <story.yaml> -out <dir>"

const usage = "usage: " + runUsage + "\n       " + renderUsage

func Run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	switch args[0] {
	case "render":
		return runRender(args[1:])
	case "run":
		return runStory(args[1:])
	default:
		return fmt.Errorf("%s", usage)
	}
}

func runStory(args []string) error {
	flags := newFlagSet("storytime run", runUsage)
	storyPath := flags.String("story", "", "the story file whose setup, steps and teardown to run")
	outDir := flags.String("out", "", "the folder to write the shots, run.log and manifest.yaml to")
	if err := parseFlags(flags, args, runUsage); err != nil {
		return err
	}
	if *storyPath == "" || *outDir == "" {
		return fmt.Errorf("-story and -out are required, usage: %s", runUsage)
	}
	return run.Run(*storyPath, *outDir)
}

func runRender(args []string) error {
	flags := newFlagSet("storytime render", renderUsage)
	pagePath := flags.String("page", "", "the page file, which lists the stories in order")
	audienceName := flags.String("audience", "", "engineer keeps every step, overview drops log and command steps and Underneath notes")
	outDir := flags.String("out", "", "the folder to write index.html and stories.pdf to")
	if err := parseFlags(flags, args, renderUsage); err != nil {
		return err
	}
	if *pagePath == "" || *outDir == "" {
		return fmt.Errorf("-page and -out are required, usage: %s", renderUsage)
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

func newFlagSet(name string, subcommandUsage string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "usage: "+subcommandUsage)
		flags.PrintDefaults()
	}
	return flags
}

// parseFlags rejects arguments left after the flags.
func parseFlags(flags *flag.FlagSet, args []string, subcommandUsage string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %q, usage: %s", flags.Args(), subcommandUsage)
	}
	return nil
}
