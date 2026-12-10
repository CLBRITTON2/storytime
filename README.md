# storytime

storytime turns short stories about a person using an app ("Alice's office adds a proxy") into one page of numbered
screenshots with captions. Each story is a YAML file that lists its steps: a screenshot, a web page in a browser frame,
a few log lines or a command and its output, each with a caption that says what the person sees or does. `storytime render` writes the page as one
self-contained `index.html` and as `stories.pdf`, a single long PDF page.

The same story files make two pages: `engineer` shows every step and the "Underneath" notes on how it works inside,
`overview` shows only the screenshots, numbered with no gaps.

## Install

Needs Go 1.27 or later. The PDF is printed by headless Chrome, or Edge when Chrome is not installed.

```
go install github.com/CLBRITTON2/storytime/cmd/storytime@latest
```

## Example

`stories/alice.yaml`, with its screenshots in `stories/shots/`:

```yaml
title: Alice's office adds a proxy
who: The proxy at `127.0.0.1:3161` needs no login. Alice opens the app's settings.
steps:
  - shot: shots/editor.png
    caption: She picks Manual, types the host and port, and clicks Save.
  - browser: shots/page.png
    url: http://hello.ziti
    caption: The page loads, now through the proxy.
  - log: Proxy log, 127.0.0.1:3161
    lines:
      - time: "16:19:40"
        text: "controller: no login"
        mark: failed
      - time: "16:19:41"
        text: "controller: allowed, no login needed"
        mark: ok
    caption: The proxy log shows the app reaching its server through the proxy.
  - command: app status
    output: "proxy: http://127.0.0.1:3161"
    caption: The app's status shows the proxy.
    audience: engineer
under:
  text: The app uses the new proxy for each new connection at once, with no restart.
```

`stories/page.yaml` lists the stories in order:

```yaml
title: Proxy support
summary: The app can now reach its server through a company's HTTP proxy.
tested: Every story was run on a test machine with a test proxy that logs each connection.
stories:
  - alice.yaml
```

```
storytime render -page stories/page.yaml -audience overview -out site
```

`site/index.html` then shows a dark header with the title, the summary and "How it was tested" boxes, a link to each
story, and Alice's story as a card: her two screenshots side by side, numbered 1 and 2 with their captions under them.
The `browser` step shows its shot inside a browser frame with `http://hello.ziti` in the address bar. With
`-audience engineer` the log and the command show as dark terminal cards, numbered 3 and 4, in the same rows of three
as the screenshots. The log card shows each line's time in its own column, a line marked `ok` in green and one marked
`failed` in red. The Underneath note follows the steps.

## Rules

`storytime render` stops with an error naming the story file and the step when:

- a `shot`, `browser` or `log` step has no caption, or a caption has more than two sentences
- a `shot` or `browser` file does not exist
- a step sets none or more than one of `shot`, `browser`, `log` and `command`
- a `browser` step has no `url`, or another step has one
- a log line's `mark` is not `ok` or `failed`
- a step's `audience` is not `engineer` or `overview`

Text in backticks shows as code. A blank line in `summary` or `tested` starts a new paragraph.

## Run a story

`storytime run` drives the real app and takes the shots itself:

```
storytime run -story examples/notepad/shopping-list.yaml -out examples/notepad/out
storytime render -page examples/notepad/page.yaml -audience overview -out site
```

It runs the story's `setup` commands, then each step's `do` actions, then its `teardown`, which also runs when a step
fails. It writes the shots to `out/shots`, what each action did to `out/run.log`, and `out/manifest.yaml`, the story
as `storytime render` reads it. A failed step stops the run with the step, the action and the error.

A run story sets `shell`, the command line each `setup`, `teardown` and `command` is appended to, and `drivers`, the
programs that click and take shots, each a name and its command line. A step's `driver` names the one its actions go
to, and a story with one driver may leave it out. Every driver starts after `setup` and stops after `teardown`:

```yaml
drivers:
  web: [node, ../../drivers/web/driver.ts]
  windows: [../../drivers/windows/bin/driver.exe]
steps:
  - driver: web
    do: [{open: {url: 'http://127.0.0.1:8642/'}}, {shot: {window: Get a library card}}]
    caption: Sam opens the library's sign-up page.
  - driver: windows
    do: [{shot: {window: Notepad}}]
    caption: Sam opens Notepad.
```

Each step's `do` lists actions, and its last one makes the step's card:

- `click`, `type`, `pick`: a control in a `window` (a part of its title), found by its `id` or `name`. A `pick` with
  neither picks its `item` in whichever combo box of the window lists it, with the Windows driver only.
- `shot`: the `window`, cut to `crop` (`x`, `y`, `width`, `height` in the window's pixels) when given.
- `browse`: the page at `url` in a headless browser, `width` by `height` pixels. The browser connects directly, never
  through the Windows proxy.
- `log`: the lines of `file` that match `match` and were written while the step ran. A named group `time` fills the
  time column, `text` the line's text, and a line that matches `ok` or `failed` is marked so.
- `command`: a command and its output. A command that exits non-zero fails the step.
- `console`: moves the Windows session of `user`, who is signed in already, to the screen. It makes no card.
- `open`: the web driver opens the page at `url` in a new tab. A relative `url` is a file relative to the story file.
  It makes no card.
- `use`: the actions named `name` in the story's `actions` file, a YAML file of named action lists next to the story.
  Each `${key}` in them becomes the value `with` gives for `key`:

  ```yaml
  # actions.yaml
  open-editor:
    - click: {window: My App, name: Settings}
    - pick: {window: My App, item: '${mode}'}
  # the story
  actions: actions.yaml
  steps:
    - do: [{use: {name: open-editor, with: {mode: Manual}}}, {shot: {window: My App}}]
  ```

A step's `expect` is text that must be in the shot's window, the page, the log lines or the command output, or the run
fails. A shot, page or log is retaken until the text shows, for up to 15 seconds. A command runs once.

The driver is any program that reads one JSON request per line on stdin, `{"id", "action", "args"}`, and answers each
with one line on stdout, `{"id", "ok", "error", "files", "text", "url"}`. A shot reply with a `url` becomes a
`browser` card showing that URL.

`drivers/windows/bin/driver.exe` drives Windows apps through UI Automation with FlaUI, where `id` is the control's
automation id and `name` its name. Build it once with .NET 9: `dotnet publish drivers/windows/driver -o
drivers/windows/bin`, and run its tests with `dotnet test drivers/windows/tests` on the interactive console session,
since some start the driver on a test window. It clicks, types and picks through the control's own UI Automation
pattern, which works while another window is in front, and uses the real mouse and keyboard, bringing the window to
the front first, only for a control with no such pattern. Its log line in `run.log` names the pattern each action
used. A shot copies the window's own pixels through Windows' window capture, so a window on top of it does not show,
and neither does a menu or drop-down list the window opened, which is a window of its own. Run it on the interactive
console session. Its `console` action runs `tscon` as SYSTEM, so storytime must run elevated for it.

`drivers/web/driver.ts` drives web pages through Playwright in a headless Microsoft Edge, 800 by 600 pixels, which
connects directly, never through the Windows proxy. It needs Node 24 or later and Edge: run `npm install` in
`drivers/web` once. A `window` is a part of the page's title, an `id` the element's `id` or `data-testid`, and a
`name` its label or its accessible name. Playwright waits for the element. `type` fills a field, `pick` picks an
`item` in a `select` or a combo box, and `shot` takes the page's visible area, with no `crop`. With `--browser` on its
command line in the story's `drivers`, it runs another browser: the path of a Chromium browser's exe (Chrome, Brave),
or `firefox`, which is Playwright's own Firefox build. Run `npx playwright install firefox` in `drivers/web` once for
it and for `npm test`, since Playwright cannot drive an installed Firefox. A browser path that does not exist fails
the run.

```yaml
drivers:
  web: [node, ../../drivers/web/driver.ts, --browser, 'C:/Program Files/BraveSoftware/Brave-Browser/Application/brave.exe']
```

A step with the web driver:

```yaml
- do:
    - type: {window: Get a library card, name: Full name, text: Sam Lee}
    - pick: {window: Get a library card, name: Pick up at, item: Hillcrest}
    - click: {window: Get a library card, name: Get my card}
    - shot: {window: Get a library card}
  expect: Your card is ready
  caption: Sam signs up, and the page says her card is ready.
```

`examples/web/library-card.yaml` serves its page from its own folder on port 8642 and needs no network.
`examples/mixed/mixed.yaml` drives that page with the web driver and Notepad with the Windows driver in one story.

The Notepad example expects Notepad's "When Notepad starts" setting at "Start new session and discard unsaved
changes", so it opens with an empty tab.
