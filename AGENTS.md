# Repository Guidelines

## Product Context

- Read `CONTEXT.md` before non-trivial work and use its canonical terminology in code, documentation, planning, and reviews.
- Do not treat a topic, layout, visual direction, or CSS implementation as a new Preset or Theme without crossing the product-decision boundary explicitly.

## Live architecture diagram

- `docs/architecture/live/blueprint.mmd` is the canonical system-boundary map. Code and `CONTEXT.md` own CLI flags, schemas, libraries, and limits.
- Update `docs/architecture/live/blueprint.mmd` in the same change only when durable ownership, persistence, trust, or delivery boundaries change.
- Replace or regroup existing nodes before adding new ones. Keep L0 within `12` nodes, `16` edges, natural width `<= 1100px`, height `<= 1400px`, at most `3` rendered lines per node, and labels on at most half of all edges.
- Do not append CLI flags, library inventories, numeric constants, or subcommand lists to `blueprint.mmd`. See `docs/architecture/live/README.md`.

## Localization

- Do not add CJK literals outside recognized localization paths.
- Put translated strings under `**/i18n/**`, `**/locales/**`, or locale-named files such as `*.zh-CN.ts`.
- Runtime assets such as `src/shared/deck.js` must consume compiler-injected locale data and keep English fallbacks.
- Before shipping, inspect staged added lines with `git diff --cached --unified=0 | rg --pcre2 '^\+(?!\+\+).*\p{Script=Han}'`.
- Non-localization CJK additions block `/ship`.

## Chart guidance

- Accept changes to `skill/blueprint/references/chart-method.md` or the Skill's chart routing with a side-by-side run of one brief by the same model, with and without the change. A correctness review alone does not show that agents follow the guidance.
- When a re-run shows an existing prose rule was not followed, replace it with a copyable pattern or a computed check instead of adding more prose.
