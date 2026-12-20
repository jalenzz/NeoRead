# Open the example paper

A new library already contains the paper `Attention Is All You Need`. The user opens it from the papers library and reads the PDF.

## Sub-features

- `example-visible` shows the seeded paper in the papers library.
- `example-select` opens the paper detail from the list.
- `example-read` opens the PDF reader from `开始阅读`.
- `example-page` moves from the first PDF page to the next page.

## How to get to it (user POV)

- Start NeoRead with `pnpm dev` or `pnpm dev:macos`. The papers library lists `Attention Is All You Need`.
- Click the paper row, then choose `开始阅读`.
- Double-click the paper row, or focus it and press Enter.

## Driving it with control-neoread

Preconditions:

- `control-neoread doctor` reports `"ok": true`.
- `cli -- list --json` contains title `Attention Is All You Need`.

- **Open UI.** Run `control-neoread browser goto`. The helper accepts onboarding dialogs. The library switch button is visible.
- **See paper.** Run `control-neoread browser wait --text "Attention Is All You Need"`. The papers list shows that title.
- **Select paper.** Run `control-neoread browser click --role row --name "Attention Is All You Need"`. The detail button `开始阅读` appears.
- **Open reader.** Run `control-neoread browser click --role button --name "开始阅读"`. If the paper was opened before, the button is `继续阅读 · <percent>%`. The reader shows `下一页`.
- **Turn page.** Run `control-neoread browser click --role button --name "下一页"`. The page control changes from the first page.
- **Proof.** Run `control-neoread browser snapshot --path "$EVIDENCE/open-example-paper.aria.txt"` and `control-neoread browser screenshot --path "$EVIDENCE/open-example-paper.reader.png"`. Also run `control-neoread cli -- list --json` and save stdout to `$EVIDENCE/open-example-paper.list.json`. The screenshot shows the PDF reader. The JSON still lists `Attention Is All You Need`.

## Gotchas

- A fresh library shows `选择你的首语言` and `欢迎使用 NeoRead`. `goto` dismisses both. The tour overlay otherwise blocks paper-row clicks.
- A single click on a paper row selects it. It does not open the reader.
- Default library mode is papers. Do not look for `看看示例文档` on this screen.
- The first launch of an empty library always seeds this paper. A missing paper means the library was not new, or seeding failed.
- On the mygo path, launch with `launch --macos`. The same clicks run through `mygo-automation`.
