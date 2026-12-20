# NeoRead verification map

This directory is the maintained source for verifying NeoRead user-facing behavior. Read this index before driving the app, then follow the matching feature file.

## Baseline preconditions

- Web checkout: `.cursor/skills/verify-neoread/scripts/control-neoread launch` runs `pnpm dev` at `http://127.0.0.1:5173` with library `<repo>/.neoread`.
- macOS shell checkout: `.cursor/skills/verify-neoread/scripts/control-neoread launch --macos` runs `pnpm dev:macos`. The window loads the local Go service. The library path comes from `window.neoreadDesktop.libraryLocation()`.
- A new library seeds the paper `Attention Is All You Need`.
- Run `control-neoread doctor` and require `"ok": true`.
- `control-neoread browser goto` dismisses the first-language dialog and the welcome tour when they appear.
- Never drive an instance that this verification run did not start.
- `pnpm dev` ports `5173` and `17840` are exclusive.

## Driving conventions

- Start from `control-neoread browser goto` unless a recipe says otherwise.
- Prefer accessible names listed in the skill body.
- Run UI actions through `control-neoread browser`. On the mygo path that helper talks to `mygo-automation`.
- Run CLI checks through `control-neoread cli -- <command>`.
- Keep proof artifacts. Cleanup must not remove them.

## Proof and skip reporting

- Capture the action and the resulting state.
- UI proof includes a text snapshot and a screenshot.
- Mutation proof includes `cli -- list --json`.
- If a path is unreachable, record the command and the unmet precondition.
- Do not mark a skipped entry point as verified through a different path.
- A `pnpm dev` proof does not prove the mygo window. A mygo proof does not prove `pnpm dev`.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph. It then uses exactly these H2 sections: `Sub-features`, `How to get to it (user POV)`, `Driving it with control-neoread`, `Gotchas`.

## Features

- [Open the example paper](./open-example-paper.md) covers the seeded papers library and PDF reading on both launch paths.
- [Read an EPUB](./read-epub.md) covers opening a sample EPUB on both launch paths.
- [Add sample books](./sample-books.md) covers the empty books library and the sample EPUB and PDF.
- [Search papers](./search-papers.md) covers papers library search and quick find.
- [Import a book file](./import-book.md) covers the books library import control.
- [macOS mygo shell](./macos-shell.md) covers `pnpm dev:macos` launch, PDF reading, and EPUB reading in the mygo window.
