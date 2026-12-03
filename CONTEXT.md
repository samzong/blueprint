# Blueprint Context

## Product model

Blueprint turns a conversational brief into a managed Artifact through a Preset. A Preset defines the Artifact contract. A Theme defines reusable visual language within that contract.

## Canonical terminology

### Artifact

One managed output project created through Blueprint. Its `.blueprint.json` records identity, entry point, Preset, last verified Preset version, and latest verified deployment.

### Preset

The versioned Artifact contract: intended delivery form, semantic source shape, generator, compiler or scaffold, runtime ownership, validation, preview, build, and deployment expectations. A Preset can include a default visual baseline, but a topic or visual treatment alone does not justify a new Preset.

### Theme

A reusable visual-system contract scoped to a Preset. It may define tokens, typography, surfaces, visual states, component vocabulary, composition, and responsive visual rules. It does not define business content, source schema, runtime behavior, validation, or deployment. Built-in Themes can be fixed by a Preset or explicitly selected within that Preset. Built-in Theme stylesheets stay thin and low-specificity (screened CSS custom properties, chrome styling, and starter primitives without content `!important`), while `theme-*.md` documents visual invariants and adaptable composition recipes rather than closed component allowlists. User-defined local Themes are scoped to agent-authored UI Presets (`html`, `prototype-lite`, and `prototype-full`) and stored under `$BLUEPRINT_CONFIG_DIR/themes/<id>/` (default `~/.config/blueprint/themes/<id>/`), with `STYLE.md` as the only required file and optional `theme.json` or local brand assets.

### Visual direction

A requested visual outcome not yet promoted into a reusable Theme.

### CSS

An implementation mechanism. CSS may implement shared foundations, Preset chrome, a Theme, or Artifact-specific layout. CSS is not itself a product contract.

### Layout

The spatial, reading, and navigation model of an Artifact, such as continuous or sectioned. Layout is neither a Preset nor a Theme.

### Design system

Cross-Preset visual foundations. Add a rule here only when multiple Presets need it.

### Chrome and runtime

Preset- or compiler-owned navigation, progress, controls, routing, search, and other behavior. A Theme may style these surfaces but does not own their behavior.

## Interpretation rules

- When the user informally says "CSS", "theme", "skin", "look", or "style", interpret it as a visual direction unless they explicitly request stylesheet implementation or name a supported Theme.
- When the user asks Blueprint to save or remember a reusable visual style for `html`, `prototype-lite`, or `prototype-full`, prepare a user Theme under `$BLUEPRINT_CONFIG_DIR/themes/<id>/` (default `~/.config/blueprint/themes/<id>/`) with `STYLE.md` as the only required file, show the proposed files for explicit confirmation, and never auto-discover themes from project repositories.
- A topic does not create a Preset. Choose a Preset from delivery form, reading model, interaction depth, runtime ownership, and maintenance contract.
- Promote Artifact-specific styling into a built-in catalog Theme only after it recurs across independent Artifacts.
- If an interpretation would add a Preset, built-in Theme selector, new manifest field, or compatibility obligation, surface it as a product decision before implementation.
- Treat an exact supported Preset or Theme ID as literal.

## Catalog growth model

Blueprint's reusable product catalog consists primarily of Presets and Preset-scoped Themes.

- Add or extend a Preset when the delivery form, semantic source shape, generator, compiler or scaffold, runtime ownership, validation, build, or deployment contract changes.
- Add a Theme within an existing Preset when the Artifact contract stays the same and a visual system recurs across independent Artifacts.
- Keep one-off visual requests as Artifact-specific visual direction or CSS. Do not add them to the catalog.
- Promote foundations shared by multiple Presets into the design system rather than duplicating them across Themes.
- Prefer guidance-first Markdown specifications and adaptable composition recipes paired with thin token CSS over restrictive CSS class locks, so host models retain layout and diagram agency.
- Scope every Theme to a Preset or proven shared contract. Do not introduce a universal cross-Preset Theme across compiled Presets or `dossier`. User-defined local Themes support `html`, `prototype-lite`, and `prototype-full` and snapshot into `<projectRoot>/.blueprint/theme/`.

## Sources of truth

- Supported Preset IDs: `src/project.ts`
- User theme validation, configuration, and project snapshots: `src/themes.ts`
- Preset selection and generation workflow: `skill/blueprint/SKILL.md`
- Preset contracts: `skill/blueprint/references/preset-*.md`
- Built-in Theme contracts: `skill/blueprint/references/theme-*.md`
- User theme storage: `$BLUEPRINT_CONFIG_DIR/themes/<id>/` (default `~/.config/blueprint/themes/<id>/`)
- Compiler and validator behavior: `src/presets/` and `src/cli.ts`
- System boundary diagram: `docs/architecture/live/blueprint.mmd`
