---
name: verify-neoread
description: Launch NeoRead with pnpm dev or pnpm dev:macos, drive the library and reader, and keep proof artifacts. Use when verifying NeoRead user paths on the web dev server or the macOS mygo shell.
---

# Verify NeoRead

Drive NeoRead the way a user does. Read [features/README.md](features/README.md) before choosing a path.

Two launch paths are first-class:

1. `pnpm dev` serves the React UI at `http://127.0.0.1:5173` and the API at `127.0.0.1:17840`. Library: `<repo>/.neoread`.
2. `pnpm dev:macos` starts the mygo app in `apps/server/cmd/neoread-macos`. The library service runs in the same process; the window loads the reader from `mygo://localhost/` and calls the API on that origin without a token. Library: mygo `PathUserData/library`.

Use path 2 on a checkout that has `apps/server/cmd/neoread-macos`. Use path 1 on `main` and other checkouts without the shell. `pnpm desktop` is the Electron window and is not the default here. `apps/desktop/bin/neoread` is a CLI client for side-effect checks.

`pnpm dev` binds fixed ports `5173` and `17840`. Two `pnpm dev` instances cannot run side by side. If those ports are taken, stop. Do not attach to a session you did not start.

`pnpm dev:macos` uses a random API port. Verification sets `MYGO_AUTOMATION` so `mygo-automation` can drive the window. The product command is still `pnpm dev:macos`.

## Launch

From the repository root.

Web path:

```sh
.cursor/skills/verify-neoread/scripts/control-neoread launch
```

The helper runs `pnpm dev`, waits until the log prints `NeoRead: http://127.0.0.1:5173/#token=...`, then waits until `GET /api/documents` and the Vite page both succeed.

macOS mygo path:

```sh
.cursor/skills/verify-neoread/scripts/control-neoread launch --macos
```

The helper runs `pnpm dev:macos`, waits for the automation socket, opens the mygo window, and waits until the page has `window.neoreadDesktop` and a `mygo://localhost/` URL, then reads the loopback URL and token from the library's `server.json` for side-effect checks. Ready means the window loaded the reader and the library is open.

Empty libraries seed the papers library with `Attention Is All You Need`. First launch may download the layout model and PDFium. The helper waits up to 300 seconds.

State lives in `$TMPDIR/neoread-verify-current.json`. Evidence goes to `$TMPDIR/neoread-verify-evidence/<runId>/` unless `NEOREAD_VERIFY_EVIDENCE` is set.

Install the web driver once per checkout:

```sh
pnpm --dir .cursor/skills/verify-neoread install --ignore-workspace
```

Install the mygo driver for the pinned shell version:

```sh
go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation@v1.0.0-beta.14
```

In `apps/server/cmd/neoread-macos`, `go tool mygo skills` must report MyGo `1.0.0-beta.14`. Drive the running shell with `mygo-automation`, not Chrome.

Teardown is `cleanup` below.

## Doctor

```sh
.cursor/skills/verify-neoread/scripts/control-neoread doctor
```

Read-only. For `pnpm dev`, checks pid, ports `5173` and `17840`, `.neoread/server.json`, API, Vite page, Chrome, and `playwright-core`. For `pnpm dev:macos`, checks pid, automation socket, `window.neoreadDesktop.platform === "darwin"`, loopback page URL, library path, and API. Writes `doctor.json`. Run doctor first whenever a drive step fails.

## Drive

All UI actions go through the helper.

Web path opens headless Chrome with a disposable profile and the launch token.

macOS path uses `mygo-automation eval` and `screenshot` against the mygo page window.

```sh
.cursor/skills/verify-neoread/scripts/control-neoread browser goto
```

`goto` dismisses `继续 / Continue`, the welcome tour, and the release-notes dialog when they appear. If a document tab is open, it clicks `返回文库` or `返回书库`, then waits for the library switch button.

```sh
.cursor/skills/verify-neoread/scripts/control-neoread browser click --role row --name "Attention Is All You Need"
.cursor/skills/verify-neoread/scripts/control-neoread browser click --role button --name "开始阅读"
.cursor/skills/verify-neoread/scripts/control-neoread browser wait --role button --name "下一页"
.cursor/skills/verify-neoread/scripts/control-neoread browser screenshot --path "$EVIDENCE/reader.png"
.cursor/skills/verify-neoread/scripts/control-neoread browser snapshot --path "$EVIDENCE/reader.aria.txt"
```

CLI side checks:

```sh
.cursor/skills/verify-neoread/scripts/control-neoread cli -- status --json
.cursor/skills/verify-neoread/scripts/control-neoread cli -- list --json
```

Stable handles:

- Library switch: button whose name starts with `切换到`
- Papers search: textbox `搜索论文`
- Paper row: accessible name `Attention Is All You Need`
- Open paper: button `开始阅读` after selecting the row, or double-click the row, or Enter on the focused row
- Books empty state: button `看看示例文档`
- Book cover: button `打开 <title>` or `查看 <title> 的详情`
- Reader paging: buttons `上一页` and `下一页`
- EPUB body: `[data-epub-block]`

Prefer those names over coordinates. Feature recipes live under `features/`.

## Evidence

Proof uses the real user path. Do not open a document by writing SQLite. CLI import is a separate entry and does not prove the window path.

Capture:

- The action and the resulting state
- A screenshot of the reader
- A text snapshot of the page
- `cli -- list --json` for stored state
- The feature id, launch mode, and entry point in the artifact names

Default evidence directory: `$TMPDIR/neoread-verify-evidence/<runId>/`. Print it with:

```sh
.cursor/skills/verify-neoread/scripts/control-neoread evidence
```

## Cleanup

```sh
.cursor/skills/verify-neoread/scripts/control-neoread cleanup
```

Kills only the process group recorded at launch. Never kill by process name. For `pnpm dev`, cleanup deletes `.neoread` only when launch created it. For `pnpm dev:macos`, cleanup closes the automation session and leaves the mygo library in place. Cleanup never deletes the evidence directory. After cleanup, confirm the evidence path still exists.

## Helpers

`scripts/control-neoread` is the only helper. Invoke it by the paths above.

Keep the map honest with `/maintain-verification-skill` after the UI or shell changes.
