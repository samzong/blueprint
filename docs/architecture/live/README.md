# Live architecture diagram

`blueprint.mmd` is the canonical system-boundary map for this repository. Code and `CONTEXT.md` remain authoritative for CLI flags, schemas, limits, and runtime behavior.

There is no separate publish step. Updating `blueprint.mmd` on the default branch publishes the map.

## Update rules

Update `blueprint.mmd` in the same change only when durable ownership, persistence, trust, or delivery boundaries change:

- Skill versus CLI ownership;
- Format validator, Markdown staging, or runtime ownership;
- Theme store, manifest, or Artifact disk ownership;
- preview, export, or deploy delivery boundaries.

Do not update `blueprint.mmd` for:

- CLI flag changes, subcommand additions within an existing owner, or third-party library swaps;
- numeric validation limits, tuning constants, or template text;
- internal refactors, tests, copy, or Artifact visual direction that keep the same boundaries.

## Readability budget

Keep `blueprint.mmd` as plain Mermaid `flowchart TB` that stays readable at GitHub's `894 px` width without zooming:

- Replace or regroup existing nodes before adding new ones.
- Keep L0 within `12` nodes, `16` edges, natural width `<= 1100 px`, and height `<= 1400 px`.
- Keep at most `3` rendered lines per node and short labels on at most half of all edges.
- Style every subgraph explicitly and do not hardcode `theme: base` or `themeCSS` in frontmatter.
- Keep `%% @owner <NodeId>: <paths>` comments aligned with real repository paths and match product terms to `CONTEXT.md`.
