# macOS mygo shell

`pnpm dev:macos` starts the mygo window. The window loads the local Go service. The user opens the seeded PDF and a sample EPUB in that window.

## Sub-features

- `macos-launch` starts `pnpm dev:macos` and waits until the window has `window.neoreadDesktop`.
- `macos-pdf` opens `Attention Is All You Need` and shows PDF text.
- `macos-epub` opens the sample EPUB and shows `[data-epub-block]` nodes.

## How to get to it (user POV)

- On a checkout with `apps/server/cmd/neoread-macos`, run `pnpm dev:macos`.
- Open `Attention Is All You Need` from the papers library.
- Switch to the books library, add sample documents if the library is empty, and open the sample EPUB.

## Driving it with control-neoread

Preconditions:

- The checkout has `pnpm dev:macos`.
- `mygo-automation` matches MyGo `1.0.0-beta.14`.
- `control-neoread launch --macos` has finished.
- `control-neoread doctor` reports `"ok": true` and `"mode": "macos"`.

- **Open UI.** Run `control-neoread browser goto`. The library switch button is visible.
- **Open PDF.** Run `control-neoread browser click --role row --name "Attention Is All You Need"`. Click `开始阅读`, or `继续阅读 · <percent>%` if the paper was opened before. Wait for `下一页`.
- **PDF proof.** Run `control-neoread browser wait --selector "canvas"` and `control-neoread browser wait --text "Attention Is All You Need"`. Save `macos-pdf.reader.png` and `macos-pdf.snapshot.txt`.
- **Add samples if needed.** If `cli -- list --json` has no EPUB, switch to the books library and click `看看示例文档`.
- **Open EPUB.** Switch to the books library. Click `查看 <title> 的详情` for the sample EPUB, then `开始阅读`. Wait for `[data-epub-block]`.
- **EPUB proof.** If the library is still showing, click the `阅读的结构` tab. Wait for visible chapter text such as `从问题开始`. Save `macos-epub.reader.png` and `macos-epub.snapshot.txt`. `cli -- list --json` still lists both titles.

## Gotchas

- `pnpm dev:macos` builds the web app and starts `go tool mygo dev`. It does not use ports `5173` or `17840`.
- Verification sets `MYGO_AUTOMATION`. Drive the page with `mygo-automation eval` and `screenshot`. Chrome is the `pnpm dev` driver.
- The mygo library is not `<repo>/.neoread`. Use the path doctor prints.
- Cleanup leaves the mygo library in place.
- A `pnpm dev` run does not prove this window.
- `返回文库` is a `button` with `role="tab"`. Click it by accessible name.
- Hidden reader tabs can keep `[data-epub-block]` in the DOM. Assert visible chapter text, and click the document tab if the library is still showing.
- After the first open, the detail button is `继续阅读 · <percent>%`.
- The release-notes dialog has no close button. `goto` sends Escape.
