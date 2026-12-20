# Read an EPUB

After sample books exist, the user opens the sample EPUB and moves through chapters with the table of contents.

## Sub-features

- `epub-open` opens the sample EPUB from the books library.
- `epub-toc` shows the `目录` tab.
- `epub-chapter` moves to another chapter and changes the visible text.

## How to get to it (user POV)

- Start NeoRead with `pnpm dev` or `pnpm dev:macos`.
- Switch to the books library.
- Open the sample EPUB cover.
- Use `目录` to choose another chapter.

## Driving it with control-neoread

Preconditions:

- Sample books are present. If they are not, run [sample-books](./sample-books.md) first.
- `control-neoread doctor` reports `"ok": true`.

- **Open books.** Switch to the books library.
- **Open EPUB.** Click the sample EPUB cover. Use the title from `cli -- list --json` where `type` is `epub`.
- **See chapter text.** Wait until `[data-epub-block]` exists. Use `control-neoread browser wait --selector "[data-epub-block]"`.
- **Change chapter.** Click tab `目录`, then click a later chapter entry. Confirm the visible EPUB text changed.
- **Proof.** Save snapshot and screenshot to `$EVIDENCE/read-epub.*`. Record the chapter text before and after the jump.

## Gotchas

- EPUB positions are chapter paths and block ids, not PDF page numbers. Do not assert `下一页` as EPUB proof.
- The sample EPUB title is whatever the file metadata provides. Read it from the CLI list.
- On the mygo path, wait with `browser wait --selector "[data-epub-block]"`. Do not treat a PDF page turn as EPUB proof.
