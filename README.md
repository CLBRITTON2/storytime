# storytime

Ask your AI agent how a feature works. Get a page of real screenshots from your app.

## Set up

Build it on Windows with Go 1.27, .NET 10 and Node 26, from the clone's root:

```
go build -o storytime.exe ./cmd/storytime
dotnet publish drivers/windows/driver -o drivers/windows/bin
npm install --prefix drivers/web
```

Then add `<clone>/storytime.exe mcp` to your agent as a stdio MCP server. In Claude Code:

    claude mcp add storytime -- <clone>/storytime.exe mcp

## Use

Ask your agent: "Use storytime to show an engineer merging a change that breaks production, and the on-call engineer spotting it in Grafana and rolling it back."

## How it works

1. **Explore.** Your agent drives your app through storytime's MCP tools. It lists a window's controls, clicks, types
   and takes shots, and each action returns the story step it did.
2. **Write.** It saves those steps as a story: a YAML file about one person doing one task, with a caption for
   each step.
3. **Run.** `run_story` replays the story from a clean start and takes each step's shot, log or command output. The
   story's setup builds a throwaway environment, and its teardown removes it.
4. **Render.** `render_page` turns the stories into one page (HTML, `page.png` and a one-page PDF) for one audience:
   overview, guide or engineer.

Windows apps are driven through UI Automation, web apps through Playwright in Edge.

## Example

[![A storytime page](https://github.com/CLBRITTON2/storytime/releases/download/v0.1.0/page.png)](https://github.com/CLBRITTON2/storytime/releases/download/v0.1.0/stories.pdf)
