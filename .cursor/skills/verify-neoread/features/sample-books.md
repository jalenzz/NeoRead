# Add sample books

On an empty books library, `看看示例文档` imports the bundled EPUB and PDF so the user can try reading without picking files.

## Sub-features

- `samples-empty` shows `看看示例文档` when the books library has no documents.
- `samples-add` imports `the-art-of-reading.epub` and `reading-notes.pdf`.
- `samples-list` shows both books in the books library.

## How to get to it (user POV)

- Switch the sidebar library control to books.
- On the empty books library, choose `看看示例文档`.

## Driving it with control-neoread

Preconditions:

- `control-neoread doctor` reports `"ok": true`.
- The books library has no documents. The seeded paper does not count.

- **Switch library.** Run `control-neoread browser goto`. Click the library switch button whose name starts with `切换到`. The books library is current.
- **See empty state.** Run `control-neoread browser wait --role button --name "看看示例文档"`.
- **Add samples.** Run `control-neoread browser click --role button --name "看看示例文档"`. Wait until the empty-state button disappears.
- **Confirm list.** Run `control-neoread cli -- list --json`. The JSON contains two books from the sample files.
- **Proof.** Run `control-neoread browser snapshot --path "$EVIDENCE/sample-books.aria.txt"` and `control-neoread browser screenshot --path "$EVIDENCE/sample-books.library.png"`. Save the CLI list to `$EVIDENCE/sample-books.list.json`.

## Gotchas

- `看看示例文档` appears only on the empty books library, not on the papers library.
- Sample titles come from the files, not from the file names. Assert the titles returned by `cli -- list --json`.
- If the books library already has documents, this empty-state button is absent. Report that precondition. Do not import through the API to force the button to appear.
