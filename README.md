# storytime

Ask Claude how a feature works. Get a page of real screenshots from your app.

[![A storytime page](https://github.com/CLBRITTON2/storytime/releases/download/v0.1.0/page-top.png)](https://github.com/CLBRITTON2/storytime/releases/download/v0.1.0/stories.pdf)

## Set up

Build it on Windows with Go 1.27, .NET 9 and Node 24, from the clone's root:

```
go build -o storytime.exe ./cmd/storytime
dotnet publish drivers/windows/driver -o drivers/windows/bin
npm install --prefix drivers/web
claude mcp add storytime -- <clone>/storytime.exe mcp
```

## Use

Ask Claude: "Use storytime to show an engineer merging a change that breaks production, and the on-call engineer spotting it in Grafana and rolling it back."
