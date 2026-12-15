# Writing a story page with storytime

## Steps

1. Use the app's stories folder in the working folder or a named folder. Ask for one only when none exists.
2. Keep stories, pages, the `actions` file and setup commands there.
3. Never write into the app's repo unless told to.
4. Read the storytime examples first. {{examples}} Start from one about the same app or task.
5. Read what the stories folder holds. Reuse its `actions` file, setup and page file.
6. Plan before touching the app. Read its source only when the session started in its repo or the person named it.
7. From the source, read only the story's windows, control ids and names, strings and log lines.
8. Without the source, plan with `list_controls`. Never search the disk for the source or ask for it.
9. Explore only to confirm the plan. Filter `list_controls` to one window and a name or kind.
10. Take a `shot` only when a step is in doubt or to check a card.
11. Save repeated action sequences in the `actions` file, and setup commands that worked.
12. Build a throwaway environment on 127.0.0.1 in `setup`. Remove it in `teardown`.
13. `setup` starts only what the story is not about.
14. Ask the person only for a real account, a paid service, unreachable hardware or admin approval.
15. Write the story: who, the setup, the failure if any, the fix, the proof.
16. Run it with `run_story`. Open every shot. Fix the story until each shot shows what its caption says.
    For the final run only, `storytime run -video` adds a video of the story; not while writing it. Run it in the
    session shown on the screen, since it records the screen.
17. Render `overview`, `guide` and `engineer` with `render_page`. Open each `page.png` and check it against the
    checklist.

## Checklist

- The story starts from the person's own setup, not the app's main window.
- A failure shows before its fix.
- The proof is real: a log line or a loaded page, never a shot of typed fields.
- Each step a reader needs to repeat the result is a shown step, not setup: a service, a policy, a user.
- Mark a step that only matters for repeating the result `audience: guide`.
- A user action a reader repeats gets a shot, never only a log.
- A command card shows a command the person runs, never a check the story makes.
- Each shot is the whole window. Never use `crop`.
- Captions are plain sentences about what the person sees. No internal names on `overview`.
- The page top holds only a short plain `summary` and `tested`.
- `tested` names the OS, app and version, plus one short sentence only if needed. No drivers, ports or setup.
- One page per feature, with a handful of stories. Mark edge cases `audience: engineer`.
- Open every page and shot before hand-off.

## Explore tools

- Copy the step YAML each tool returns into the story file.
- `expect` is checked against the text `shot` returns.
- Start an app with `launch`, never `run_command` or `setup`: those may run off the screen.

## Run story file

```yaml
title: Sam turns on dark mode
who: Sam, who works late, wants My App dark.
shell: [pwsh, -NoProfile, -NonInteractive, -Command]
drivers:
  app: [C:/storytime/drivers/windows/bin/driver.exe]
actions: actions.yaml
setup:
  - ./setup.ps1
teardown:
  - ./teardown.ps1
steps:
  - driver: app
    do:
      - launch: {program: myapp.exe}
      - use: {name: open-settings, with: {page: Display}}
      - shot: {window: My App}
    expect: Dark mode
    caption: Sam opens the display settings.
    audience: guide
under:
  text: My App saves the theme in `settings.json`.
```

- `title`, `who`: one or two plain sentences each.
- `shell`: the command line each `setup`, `teardown`, `command` and `from` is appended to.
- Commands run in the story's folder.
- `driver`: the step's driver. Leave it out when the story has one driver.
- Drivers start after `setup` and stop after `teardown`.
- `teardown` also runs after a failed step. Remove everything `setup` made, and check before each removal.
- `expect`: text the last card must hold. A shot, page or log is retaken for up to 15 s; a command runs once.
- `under`: the "Underneath" note, shown only on the engineer page.
- Backticks in prose show as code.

## Actions

```yaml
- click: {window: My App, id: SaveButton}
- type: {window: My App, name: Email, text: "sam@example.com\n"}
- type: {window: My App, id: Code, from: ./code.ps1}
- pick: {window: My App, id: Theme, item: Dark}
- shot: {window: My App, mark: [Sam], height: window}
- browse: {url: "http://127.0.0.1:8080", width: 1280, height: 800}
- log: {file: C:/app/app.log, name: app.log, match: '^(?P<time>\S+) (?P<text>.*)$', ok: saved, failed: error}
- command: Get-Service MyApp
- console: {user: sam}
- open: {url: "http://127.0.0.1:8080/login"}
- download: {window: My App, name: Export, path: export.csv}
- launch: {program: myapp.exe, arguments: [--safe]}
- use: {name: open-settings, with: {page: Display}}
- use: {name: sign-in, with: {user: sam}, video: false}
```

- `window`: part of the window or page title. Name enough to tell open pages apart.
- `\n` in `text` presses Enter.
- `from`: a command, run like `setup`, whose stdout is typed. It gets the window's text in `STORYTIME_WINDOW_TEXT`.
- In a Windows file dialog, type the whole path into `id: "1148"` with `\n`, in one `type`.
- A Windows `pick` with no `id` or `name` uses whichever combo box lists `item`.
- `mark` (web only): names as `click` takes them. Each gets a box around its table row.
- `height: window` (web only): keeps the shot at 800 px for a page with a very long panel.
- `rest: false` (Windows only): shoots without waiting for the window to stop changing, for a message that hides itself
  after a few seconds, so the shot may catch an animation mid-frame.
- `browse` needs no driver and never uses the Windows proxy.
- `log` shows the lines written while the step ran. A log-only step reads from the last other step's start.
- Set `ok` and `failed` to the lines that matter: only marked lines show until Verbose is checked.
- A `command` that exits non-zero fails the step.
- `console` moves a signed-in user's session to the screen. No card.
- `open`, `download` and `launch` make no card. Their relative paths are relative to the story's folder.
- `use` runs a list from the `actions` file, replacing each `${key}` with its `with` value.
- `video: false` on a `use` cuts its actions from the video, as a command's time is cut. They still run. Set it on
  every sign-in.
- Quote a `${key}` that sits in a flow mapping value.

```yaml
# actions.yaml
open-settings:
  - click: {window: My App, name: Settings}
  - click: {window: My App, name: '${page}'}
```

## Drivers

- Windows `id` is the AutomationId; `name` is the control's whole name.
- A Windows shot shows no menus or drop-down lists: each is a window of its own.
- The web driver runs headless Edge at 1280x800. A shot shows the whole page, up to 3000 px.
- With `-video`, the web driver shows Edge at the screen's top left, and it cannot record Firefox.
- Web `id` is the element's id or `data-testid`.
- Web `name` is its label, accessible name or placeholder, else its exact visible text.
- For another browser, append `--browser <Chromium exe>` or `--browser firefox` to its `drivers` line.
- Certificate checks stay on. Trust a test CA in `setup` and remove it by thumbprint in `teardown`.

## Page file

```yaml
title: Dark mode
summary: Sam turns on dark mode, and My App keeps it after a restart.
tested: Windows 11, My App 2.3.
stories:
  - out/dark-mode/manifest.yaml
  - out/restart/manifest.yaml
```

- `stories`: `run_story` manifests in page order, relative to the page file.
- A blank line in `summary` or `tested` starts a new paragraph.
- `overview`: image cards with no `audience` or `audience: overview`. No logs, commands or Underneath.
- `guide`: image cards with no `audience`, plus every `audience: guide` card.
- `engineer`: every card except `audience: overview` ones.
