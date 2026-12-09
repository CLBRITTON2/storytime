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
