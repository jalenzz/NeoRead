---
name: verify-neoread
description: Launch NeoRead with pnpm dev, drive the library and reader UI, and keep proof artifacts. Use when verifying NeoRead user paths, checking a local instance, or capturing screenshots after a change.
---

# Verify NeoRead

Drive the running NeoRead web UI the way a user does. Read [features/README.md](features/README.md) before choosing a path.

Primary surface: React library and reader at `http://127.0.0.1:5173`, backed by the loopback API on `127.0.0.1:17840`.

Other surfaces, not the default for this skill:

- `pnpm desktop` starts the Electron window. Same product, extra packaging.
- On the macOS mygo shell branch, `pnpm dev:macos` starts `apps/macos`. That checkout is separate from this `main` skill.
- `apps/desktop/bin/neoread` is a CLI client of a running instance. Use it for side-effect checks, not as a substitute for the UI path.

`pnpm dev` binds fixed ports `5173` and `17840` and always uses `<repo>/.neoread`. Two instances cannot run side by side. If those ports are taken, stop. Do not attach to a session you did not start.

## Launch

From the repository root:

```sh
.cursor/skills/verify-neoread/scripts/control-neoread launch
```

The helper runs `pnpm dev`, waits until the log prints `NeoRead: http://127.0.0.1:5173/#token=...`, then waits until `GET /api/documents` and the Vite page both succeed.

Ready means usable:

- Empty `.neoread` is valid. First open seeds the papers library with `Attention Is All You Need`.
- The page must accept the hash token. A listening port alone is not ready.
- First launch may download the layout model and PDFium. The helper waits up to 300 seconds.

State lives in `$TMPDIR/neoread-verify-current.json`. Evidence goes to `$TMPDIR/neoread-verify-evidence/<runId>/` unless `NEOREAD_VERIFY_EVIDENCE` is set.

Install the browser driver once per checkout:

```sh
pnpm --dir .cursor/skills/verify-neoread install --ignore-workspace
```

Teardown is `cleanup` below. Do not leave `pnpm dev` running after a verification run.

## Doctor

```sh
.cursor/skills/verify-neoread/scripts/control-neoread doctor
```

Read-only. Checks that this run's pid is alive, ports `5173` and `17840` listen, `.neoread/server.json` matches this run's token, the API returns a document list, the Vite page responds, Chrome exists, and `playwright-core` is installed. Writes `doctor.json` under the evidence directory. Run doctor first whenever a drive step fails.

## Drive

All UI actions go through the helper. It opens headless Chrome with a disposable profile and the launch token.

```sh
.cursor/skills/verify-neoread/scripts/control-neoread browser goto
```

`goto` loads the token URL. On a fresh library it accepts `继续 / Continue`, then skips the welcome tour with `跳过引导` and `我是老用户～`, then waits for the library switch button.

```sh
.cursor/skills/verify-neoread/scripts/control-neoread browser click --role button --name "快速查找"
.cursor/skills/verify-neoread/scripts/control-neoread browser fill --role textbox --name "快速查找" --value "Attention"
.cursor/skills/verify-neoread/scripts/control-neoread browser click --role button --name "Attention Is All You Need"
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
- In-document search: tab `搜索`, textbox `搜索文档`
- Reader paging: buttons `上一页` and `下一页`
- Import books: button `导入文档` (native file picker)
- Import papers: button `导入论文`

Prefer those names over coordinates. Feature recipes live under `features/`.

## Evidence

Proof uses the real user path. Do not open a document by writing SQLite or by calling import APIs unless the feature file says the CLI is the user path.

Capture:

- The action and the resulting state, not only the last screen
- An ARIA snapshot and a screenshot with NeoRead UI visible
- A second view of stored state: `cli -- list --json` or `cli -- status --json`
- The feature id and entry point in the artifact names

Default evidence directory: `$TMPDIR/neoread-verify-evidence/<runId>/`. Print it with:

```sh
.cursor/skills/verify-neoread/scripts/control-neoread evidence
```

Mocks are not used. Model calls are out of scope unless a feature file adds them later.

## Cleanup

```sh
.cursor/skills/verify-neoread/scripts/control-neoread cleanup
```

Kills only the `pnpm dev` process group and Chrome pid recorded at launch. Never kill by process name. If launch created `.neoread`, cleanup deletes that directory. If `.neoread` already existed, cleanup leaves it. Cleanup never deletes the evidence directory. After cleanup, confirm the evidence path still exists.

## Helpers

`scripts/control-neoread` is the only helper. Invoke it by the paths above. If `playwright-core` is missing, run `pnpm --dir .cursor/skills/verify-neoread install --ignore-workspace`.

Keep the map honest with `/maintain-verification-skill` after the UI changes.
