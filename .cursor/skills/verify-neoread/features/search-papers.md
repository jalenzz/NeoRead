# Search papers

The papers library search and quick find let the user locate `Attention Is All You Need` by title.

## Sub-features

- `search-filter` filters the papers list with `搜索论文`.
- `search-miss` shows no matching row for a nonsense query.
- `search-quick` opens a paper from `快速查找`.

## How to get to it (user POV)

- Type in the papers library field `搜索论文`.
- Choose `快速查找`, or press the platform shortcut for quick find, then type a title.

## Driving it with control-neoread

Preconditions:

- `control-neoread doctor` reports `"ok": true`.
- The papers library contains `Attention Is All You Need`.

- **Filter hit.** Run `control-neoread browser goto`. Fill `control-neoread browser fill --role textbox --name "搜索论文" --value "Attention"`. The row `Attention Is All You Need` stays visible.
- **Filter miss.** Fill `--value "volcano-xyz"`. The row `Attention Is All You Need` is gone.
- **Clear.** Fill `--value ""`. The seeded paper returns.
- **Quick find.** Run `control-neoread browser click --role button --name "快速查找"`. Fill `--role textbox --name "快速查找" --value "Attention"`. Click the result `Attention Is All You Need`. The reader opens.
- **Proof.** Capture the filtered list and the reader with snapshot and screenshot under `$EVIDENCE/search-papers.*`.

## Gotchas

- Papers search matches title, author, venue, DOI, abstract, and tags. A miss query must be absent from those fields.
- Quick find also searches settings. Click the document result, not a settings row.
