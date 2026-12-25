# P5 AI Lab

[中文（默认）](README.md)

A local AI study assistant for the Youdao DictPen P5: a native QuickJS/Falcon MiniApp (`AI学习助手`, appid `8005262200000001`) plus a local Go bridge service. All conversation history, usage records and settings stay on the device; no WebView or external frontend framework is used.

> This is a native MiniApp tailored to the device's actual 960×266 logical screen, not an Android APK.

## Features

- **Native-style rendering**: a self-contained Markdown + LaTeX parser (`markdown.js`) and native layout components support paragraph breaks, headings, bold/italic/strikethrough, lists, quotes, code, inline and display formulas, and chemistry notation (subscripts, charges, reaction arrows, `\mathrm`, `\ce`, etc.). Text uses the system `OPPOSans` font with width-aware wrapping (`textwrap.js`).
- **Questions and follow-ups**: text questions, multi-turn follow-ups, regeneration with version switching, supplemental regeneration, essay modes, and appended scans; streaming progress with a stop button that keeps partial output.
- **Full-screen answer view**: a full-width overlay for comfortable reading and scrolling.
- **Local history**: JSON storage with a 500-entry default cap, search, sorting, incremental loading, single-entry deletion and clear-all; deleting history never affects token usage stats.
- **Usage statistics**: separates actual API usage, estimated plain-text usage and unknown multimodal requests without mixing them.
- **Display adaptation**: four themes (white / black / ink green / light blue) and 100%–180% zoom, persisted on device.

## Layout

| Path | Description |
| --- | --- |
| `tools/ai-bridge/` | Go local bridge: HTTP/SSE, JSON storage, prompts, usage, protocol adapters and tests |
| `tools/ai-bridge/selector-app/` | QuickJS MiniApp source and offline rendering tests `tests/render.test.js` |
| `tools/ai-bridge/config.example.json` | Channel configuration template (fill in your own API key; never commit real keys) |
| `apps/ai-model-selector/` | Prebuilt installable MiniApp package `ai-assistant-v2.2.1.amr` |
| `reports/` | Rendering, theme/zoom and bridge verification reports |
| `docs/使用说明.md` | Chinese user guide for the device |


## Build and test

Go bridge (Linux arm64 static binary):

```powershell
cd tools/ai-bridge
go test -count=1 ./...
$env:CGO_ENABLED='0'; $env:GOOS='linux'; $env:GOARCH='arm64'
go build -trimpath -ldflags '-s -w' -o qt-bridge-linux-arm64 .
```

MiniApp rendering regression tests (Node 20 only, no third-party packages):

```powershell
node tools/ai-bridge/selector-app/tests/render.test.js
```

The MiniApp is packaged with `aiot-vue-cli`: copy `selector-app` and `falcon-ui` into a temporary staging directory as `node_modules/falcon-ui`, then run `aiot-vue-cli build -c -q -p -d <staging>`. After installation, restart `/usr/bin/miniapp` on the device and launch the app; the bridge is auto-started by the app when needed.

## Privacy

This public repository contains no API keys, device serial numbers, user conversations, usage data, raw device logs or backups. Real credentials live only in the device-local `config.json` (mode 0600); `config.example.json` is a placeholder template. See [.gitignore](.gitignore).

## Scope

Built for personal use on your own device. API quotas and billing follow each model provider's terms; supported protocols and verified boundaries are documented in `tools/ai-bridge/README.md`.
