# SVG diagrams

Use standalone `.svg` files for system boundaries, runtime topology, data flow, protocol flow, component ownership, and concept explainers.
The agent owns research, message, composition, typography, color, paths, and every SVG primitive.
Blueprint owns source validation, an isolated preview viewer, and deterministic SVG/PNG export.

## Source

Author a complete standalone `<name>.svg` file directly (for example, `diagram.svg` or `system-map.svg`).
Do not replace it with Mermaid, a node list, coordinates in JSON, or a generated card grid. Author the SVG directly after inspecting the actual project.

The root `<svg>` must provide:

- `xmlns="http://www.w3.org/2000/svg"`
- `data-blueprint-diagram="true"`
- a `viewBox` with positive integer pixel dimensions as the only root dimension; omit root `width` and `height`
- one non-empty `<title>` and `<desc>`

Use unique IDs. Keep all fonts, styles, markers, filters, patterns, and vector artwork inline. Raster imagery may use `data:image/...`; external URLs, scripts, event handlers, nested SVGs, and `foreignObject` are rejected.

## Init, check, and preview

```bash
blueprint init <output-dir>
blueprint check <output-dir|diagram.svg>
blueprint preview <output-dir|diagram.svg> --open
```

When the diagram lives in its own Artifact directory (such as `.local/<slug>/<slug>.svg`), run `blueprint init <output-dir>` (or `blueprint init <output-dir>/<slug>.svg`) so `.blueprint.json` records `entry: "<slug>.svg"` and `blueprint list` / `bp` TUI discover it without writing an `index.html` on disk.
`blueprint preview <output-dir|file.svg>` renders the SVG inside an isolated in-memory viewer with live reload without modifying or shadowing any sibling `index.html` in the same directory.
Inspect the rendered result until hierarchy, spacing, connector routes, exact copy, and edge crops survive at the intended size.

Do not ask the user to provide nodes, coordinates, colors, or a Theme. Infer them from the repository and the requested message. Ask one question only when the intended audience or architecture altitude would materially change the diagram.

## Export and reuse

```bash
blueprint export diagram.svg --format svg --output exported.svg
blueprint export diagram.svg --format png --output diagram.png
blueprint export diagram.svg --format llms --output diagram.llms.txt
```

`blueprint export` accepts a `.svg` file, a managed `.svg`-entry Artifact directory, or legacy project directories containing `src/diagram.svg`.
SVG export preserves the canonical drawing (refusing to overwrite the source file). PNG export renders that same SVG via `wazero` `resvg`. LLMs export extracts `<title>`, `<desc>`, `viewBox`, optional `data-bp-node` / `data-bp-edge` (`data-bp-from`, `data-bp-to`, `data-bp-label`) topology, and text labels into Markdown; the preview viewer also exposes a `Copy for AI` button for the same Markdown payload. When a diagram belongs inside a `page`, `slides`, or `docs` Artifact, validate and visually inspect the SVG first, then embed it directly or export PNG/SVG.
