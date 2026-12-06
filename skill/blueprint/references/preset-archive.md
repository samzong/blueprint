# Preset: archive

Use this contract for a searchable, downloadable collection of Markdown documents.

## Source

```text
<project>/
  src/
    archive.json
    style.css          # optional custom styles
    docs/**/*.md
  index.html           # generated
  llms.txt             # generated
  llms-full.txt        # generated
  .blueprint.json      # managed
```

`archive.json` requires `title` and accepts:

- `lang`: valid language tag; defaults to `en`
- `downloadName`: ZIP filename; defaults to `<project>.zip`
- `sourceUrl`: optional HTTP or HTTPS base URL for the original documents, such as a repository blob path. It adds a source link per document and in the sidebar.

## Compilation and validation

During `create` and `StageSite`, the compiler reads `src/docs/**/*.md`, ignores hidden paths and `node_modules`, places a root `README.md` first, and derives navigation labels from the first H1 or filename.
It renders GitHub Flavored Markdown with auto heading IDs at compile time using `goldmark`, so the generated `index.html` never fetches Markdown files at runtime.
The compiler checks every relative `.md` link against the collected document set and rejects broken links, escaping paths, and unsafe link schemes (`javascript:`, `vbscript:`, `file:`, `data:`).

The archive interface follows `lang`: Chinese projects use Chinese search, download, count, and empty-state labels, and other languages use the English fallback.
The compiler also writes `llms.txt` (document index) and `llms-full.txt` (every document concatenated with `=== path · title ===` markers) beside `index.html`.
Both files are deterministic, contain the Markdown path of each document, and include the source URL when `sourceUrl` is set.

## Styling

The compiler provides a neutral `:where(...)` reader shell built on `--bp-*` custom properties (`--bp-bg`, `--bp-surface`, `--bp-muted`, `--bp-fg`, `--bp-fg-muted`, `--bp-border`, `--bp-accent`, `--bp-accent-fg`, `--bp-font-sans`, `--bp-font-mono`, and `--bp-radius`).
Customize the reader appearance freely in `src/style.css`, pass `--theme <id>` for a user Theme, or pass `--theme win98-web` when a classic retro palette is requested.
`src/style.css` rejects `file://` URLs, hidden paths, and `</style` tags.

## Runtime behavior

- The sidebar groups documents by their `docs/` path segments. Groups are collapsible, keep their state across navigation, and render files before subdirectories at each level.
- Search filters titles and paths immediately and expands every matching group. Clearing search restores the previous collapsed groups.
- Hash routes preserve direct links and reloads.
- ZIP download preserves relative Markdown paths.
- Mermaid loads only when the active document contains a diagram.
- The agent block copies the active document as Markdown and copies the absolute `llms-full.txt` URL. It links both agent files with paths resolved from the page location. On narrow screens, the block starts collapsed and opens with one click.
- A configured `sourceUrl` adds an `Original ↗` link in the document meta line.

## Build

```bash
blueprint create archive <project> [--theme <id> | --no-theme]
blueprint check <project>/index.html
blueprint preview <project>/index.html --open
```

## Content rules

- Use `README.md` as the landing document and one H1 per document.
- When current and historical documents coexist, use the root `README.md` to state the source hierarchy and make clear that dated material is not the current product contract.
- Preserve evidence labels, code fences, tables, quotes, and lists.
- Use fenced `mermaid` blocks only when a diagram improves the document.
- Put project-specific visual overrides in `src/style.css`.
- Edit Markdown sources, never the generated HTML or compiler CSS/runtime.
