package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CLBRITTON2/storytime/internal/mcpserver"
	"github.com/CLBRITTON2/storytime/internal/render"
	"github.com/CLBRITTON2/storytime/internal/run"
	"github.com/CLBRITTON2/storytime/internal/story"
)

const renderUsage = "storytime render -page <page.yaml> -audience <engineer|guide|overview> -out <dir>"

const runUsage = "storytime run -story <story.yaml> -out <dir> [-video]"

const mcpUsage = "storytime mcp"

const usage = "usage: " + runUsage + "\n       " + renderUsage + "\n       " + mcpUsage

func Run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	switch args[0] {
	case "render":
		return runRender(args[1:])
	case "run":
		return runStory(args[1:])
	case "mcp":
		return serveMCP(args[1:])
	default:
		return fmt.Errorf("%s", usage)
	}
}

func runStory(args []string) error {
	flags := newFlagSet("storytime run", runUsage)
	storyPath := flags.String("story", "", "the story file whose setup, steps and teardown to run")
	outDir := flags.String("out", "", "the folder to write the shots, run.log and manifest.yaml to")
	video := flags.Bool("video", false, "record the run and write it to the folder as <story name>.webm; for the final run, "+
		"since it holds each action for a second")
	if err := parseFlags(flags, args, runUsage); err != nil {
		return err
	}
	if *storyPath == "" || *outDir == "" {
		return fmt.Errorf("-story and -out are required, usage: %s", runUsage)
	}
	if !*video {
		return run.Run(*storyPath, *outDir)
	}
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return errors.New("-video needs ffmpeg on the PATH: winget install Gyan.FFmpeg")
	}
	return run.RunWithVideo(*storyPath, *outDir, ffmpegPath)
}

// serveMCP finds the drivers next to the storytime executable, as a clone builds them.
func serveMCP(args []string) error {
	if err := parseFlags(newFlagSet(mcpUsage, mcpUsage), args, mcpUsage); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	cloneDir := filepath.Dir(executable)
	drivers := mcpserver.BuiltDrivers(cloneDir)
	return mcpserver.Serve(context.Background(), &mcp.StdioTransport{}, drivers, filepath.Join(cloneDir, "examples"), os.Stderr)
}

func runRender(args []string) error {
	flags := newFlagSet("storytime render", renderUsage)
	pagePath := flags.String("page", "", "the page file, which lists the stories in order")
	audienceName := flags.String("audience", "", "engineer keeps every step, overview drops log and command steps and Underneath notes, "+
		"guide keeps the unmarked shot and browser steps and the steps marked guide")
	outDir := flags.String("out", "", "the folder to write index.html, stories.pdf and page.png to")
	if err := parseFlags(flags, args, renderUsage); err != nil {
		return err
	}
	if *pagePath == "" || *outDir == "" {
		return fmt.Errorf("-page and -out are required, usage: %s", renderUsage)
	}
	return render.RenderPage(*pagePath, story.Audience(*audienceName), *outDir)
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
