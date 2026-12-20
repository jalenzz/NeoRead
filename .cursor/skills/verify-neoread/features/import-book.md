# Import a book file

The books library `导入文档` control opens a file picker so the user can add a local EPUB or PDF.

## Sub-features

- `import-open` shows `导入文档` on the books library.
- `import-file` adds a chosen EPUB or PDF to the books library.
- `import-list` shows the new title in the library and in `cli -- list --json`.

## How to get to it (user POV)

- Switch to the books library.
- Choose `导入文档`.
- Pick a local `.epub` or `.pdf`.

## Driving it with control-neoread

Preconditions:

- `control-neoread doctor` reports `"ok": true`.
- A fixture file exists. The repo samples are `apps/web/public/samples/the-art-of-reading.epub` and `apps/web/public/samples/reading-notes.pdf`.

- **Switch library.** Open the books library.
- **Choose import.** Run `control-neoread browser click --role button --name "导入文档"`. A native file picker opens.
- **Proof of the control.** If the harness cannot complete the native picker, record that failure and stop. Do not replace this path with `cli -- import` and call it verified.
- **CLI import is a separate entry.** `control-neoread cli -- import <abs-path>` is the terminal path. Prove it on its own, with `cli -- list --json` as the stored-state check.

## Gotchas

- Headless Chrome may not expose the native file picker. That is a harness limit. Report it. Do not weaken the UI journey.
- Papers use `导入论文` and a different dialog. Do not use the books import button on the papers library.
- Duplicate imports reuse the existing document. Assert the title list, not a growing count, when the file is already present.
