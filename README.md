# storytime

storytime turns short stories about a person using an app ("Alice's office adds a proxy") into one page of numbered
screenshots, web pages and log lines with captions, as HTML and a one-page PDF. Claude writes the stories: it reads
the app's code, tries each step in the running app (Windows apps through UI Automation, web pages through
Playwright), and renders an overview, a guide with every step to repeat it, and a page for engineers.

Build it on Windows with Go 1.27, .NET 9 and Node 24, from the clone's root:

```
go build -o storytime.exe ./cmd/storytime
dotnet publish drivers/windows/driver -o drivers/windows/bin
npm install --prefix drivers/web
claude mcp add storytime -- <clone>/storytime.exe mcp
```

Then ask Claude for stories about a feature: "Write stories for the new proxy settings". It asks which folder to keep
them in the first time, and reuses what that folder holds next time.

The example, `examples\release`, runs on any Windows 11 PC with the tools above, with no admin rights: Maya shortens a
timeout in a Gitea pull request and Alex merges it, then the checkout service fails after the deploy and Grafana shows
the failures climb until Alex sets the timeout back. Run `pull-request.yaml` and then `on-call.yaml` with
`storytime run`, then render `page.yaml`. Its setup downloads Gitea, Prometheus and Grafana into
`examples\release\.lab`.
