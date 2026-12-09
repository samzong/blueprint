# Kind: docs

Use this contract for a searchable, downloadable collection of Markdown documents with `llms.txt` and `llms-full.txt` sidecars.

## Source

```text
<project>/
  src/
    docs.json          # or legacy src/archive.json
    style.css          # optional custom styles
    docs/**/*.md
  index.html           # generated
  llms.txt             # generated
  llms-full.txt        # generated
  .blueprint.json      # managed
```

`docs.json` (or legacy `archive.json`) requires `title` and accepts:

- `lang`: valid language tag; defaults to `en`
- `downloadName`: ZIP filename; defaults to `<project>.zip`
- `sourceUrl`: optional HTTP or HTTPS base URL for the original documents, such as a repository blob path. It adds a source link per document and in the sidebar.
- `theme`: optional saved Theme ID from `./.blueprint/themes/<id>/` (project scope) or the active user Themes directory (`blueprint theme dir`, default `~/.config/blueprint/themes/<id>/`). Unknown theme names fail compilation. Prefer applying Themes through CLI `--theme <id>`.

## Compilation and validation

During `blueprint build`, the compiler reads `src/docs/**/*.md`, ignores hidden paths and `node_modules`, places a root `README.md` first, and derives navigation labels from the first H1 or filename.
It renders GitHub Flavored Markdown with auto heading IDs at compile time using `goldmark`, rewrites internal relative `.md` links to hash routes in Go, and transforms fenced `mermaid` blocks into `<pre class="mermaid">` blocks so the generated `index.html` never parses Markdown in the browser.
The compiler checks every relative `.md` link against the collected document set and rejects broken links, escaping paths, and unsafe link schemes (`javascript:`, `vbscript:`, `file:`, `data:`).

The docs interface follows `lang`: Chinese projects use Chinese search, download, count, and empty-state labels, and other languages use the English fallback.
The compiler also writes `llms.txt` (document index) and `llms-full.txt` (every document concatenated with `=== path · title ===` markers) beside `index.html`, and records their SHA-256 hashes in `<meta name="blueprint:outputs">`.
If `index.html`, `llms.txt`, or `llms-full.txt` is hand-edited, `blueprint build` refuses to overwrite it.

## Styling

The compiler provides a neutral `:where(...)` reader shell inside `@layer blueprint-runtime` built on `--bp-*` custom properties (`--bp-bg`, `--bp-surface`, `--bp-muted`, `--bp-fg`, `--bp-border`, `--bp-accent`, `--bp-accent-fg`, `--bp-font-sans`, `--bp-font-mono`, and `--bp-radius`).
When a user Theme is active via `--theme <id>`, `docs.json` `"theme"`, or a compatible default Theme, `blueprint build` compiles `theme.json` `palettes`, `assets/theme.css` (with relative Theme assets inlined as data URIs), and optional `assets/theme.js` in `@layer theme` before unlayered `src/style.css`.
Customize the reader appearance freely in `src/style.css` or pass `--theme <id>` for a user Theme.
`src/style.css` rejects `file://` URLs, hidden paths, and `</style` tags.

## Runtime behavior

- The sidebar groups documents by their `docs/` path segments. Groups are collapsible, keep their state across navigation, and render files before subdirectories at each level.
- Search ranks matching documents across titles, headings, paths, and full Markdown text, displays highlighted context snippets and clickable heading chips, and supports `/` or `Ctrl/Cmd+K` focus, `Escape` reset, and arrow-key navigation. Clearing search restores the folder tree and its previous collapsed groups.
- Hash routes (`#/<slug>` and `#/<slug>#<heading-id>`) preserve direct links, in-page heading anchors, and reloads.
- ZIP download preserves relative Markdown paths.
- Mermaid loads lazily only when the active document contains `<pre class="mermaid">`.
- The agent block copies the active document as Markdown and copies the absolute `llms-full.txt` URL. It links both agent files with paths resolved from the page location. On narrow screens, the block starts collapsed and opens with one click.
- A configured `sourceUrl` adds an `Original ↗` link in the document meta line.

## Initialize and build

```bash
blueprint init --docs <project> [--theme <id> | --no-theme]
blueprint build <project>
blueprint check <project> --rendered --json
blueprint preview <project> --open
```

For quick ad-hoc browsing without creating a project, run `blueprint preview <markdown-dir>` directly.

## Content rules

- Use `README.md` (or `index.md`) as the landing document and one H1 per document.
- When current and historical documents coexist, use the root `README.md` to state the source hierarchy and make clear that dated material is not the current product contract.
- Preserve evidence labels, code fences, tables, quotes, and lists.
- Use fenced `mermaid` blocks only when a diagram improves the document.
- Put project-specific visual overrides in `src/style.css`.
- Edit Markdown sources under `src/docs/`, never the generated HTML or sidecars.
