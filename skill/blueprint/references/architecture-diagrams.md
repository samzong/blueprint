# Architecture diagram direction

The user should be able to say “draw an architecture diagram” and receive a composed diagram, not a schema to fill in. Inspect the live repository, determine the one message the diagram must make obvious, and directly author a complete standalone `<name>.svg` file with `data-blueprint-diagram="true"`.

## Start from system truth

Trace the actual entrypoints, runtime flow, storage, public surfaces, external dependencies, and ownership boundaries. Use current code and accepted architecture documents; ordinary README prose is supporting evidence. When refreshing an existing architecture diagram, draw the current system state from scratch instead of carrying forward historical migration or cleanup framing.

The requester is the author, not the target reader. Identify who the diagram is for and what background knowledge they bring; unless maintainer internals are requested, target developers who have not read the source code—explain mechanisms by cause and effect, omit third-party library names, internal helper identifiers, and low-level flags, and keep at most top-level directory anchors.

Choose one altitude and omit facts that do not help its message. Write a conclusion-led title and keep node copy to scannable short phrases (at most two brief lines per item, never multi-sentence paragraphs). An arrow must mean data flow, invocation, dependency, or ownership transition; remove decorative connectors.

## Shared visual DNA

The System boundary map and Execution pipeline poster patterns are visual anchors, not rigid templates. Preserve these shared traits:

- One clear thesis, visible before any component detail.
- Large canvas, disciplined whitespace, and a deliberate reading direction.
- Strong sans headings or an intentional hand-drawn voice. Use monospace only for code facts.
- Thin outlines, restrained rounded corners, sparse shadows, and semantic color.
- Starter semantic color slots: blue for entry or control, orange for selection or execution, green for local or provider success, purple for data or semantic work, and black for evidence rails. Adapt these color slots when the user requests a specific brand palette or visual direction.
- Labels belong to the line or boundary they explain. Avoid legends that make the reader translate the drawing.
- Every region has a reason to occupy its area. Empty space can create hierarchy, but it must not reveal an unfinished composition.

## Composition patterns

Use a System boundary map when the main story is ownership and flow. Favor a warm or soft canvas, rounded boundary regions, a vertical or hybrid path, generous gaps, and carefully routed connectors. In this pattern, sources feed a core, the core exposes interfaces, and peers or external systems stay visibly outside it.

Use an Execution pipeline poster when the main story is an exact execution path. Favor a hard top rule, a conclusion headline, strict modular lanes, numbered stages, dense alignment, and a dark evidence rail. In this pattern, entrypoints, pipeline stages, processes, provider surfaces, and lifecycle evidence read left to right.

Adapt either pattern to the system. Do not turn them into named user options or mix both mechanically. A diagram can borrow the poster's evidence rail inside a System boundary map when the content earns it.

## Direct drawing workflow

1. Inspect the project and state the diagram's one-sentence thesis internally.
2. Sketch the major visual regions and reading order before adding detail.
3. Write the complete SVG directly, including type hierarchy, shapes, connectors, and small icons. Add optional `data-bp-node="<id>"` and `data-bp-edge="<from>-><to>"` (or `data-bp-from` / `data-bp-to` + `data-bp-label`) attributes on major nodes and connectors so `blueprint export --format llms` and the preview viewer's `Copy for AI` button preserve exact directed topology for downstream agents.
4. For a dedicated Artifact directory (such as `.local/<slug>`), run `blueprint init <output>` to record `.blueprint.json` so `bp list` and `bp` discover it, then run `blueprint check <output>` and `blueprint export <output> --format png`. For a loose `.svg` inside a shared folder (such as `docs/`), run `blueprint check <file.svg>` and `blueprint export <file.svg> --format png` directly.
5. Inspect the exported PNG at full size and thumbnail size (or `blueprint preview <output|file.svg> --open`), and revise visible imbalance, collision, repetition, weak hierarchy, misleading routes, and clipped text.
6. Give the user the managed Artifact directory (or standalone `.svg` / exported PNG) after the composition is accepted.

Never stop at structural validity. A valid but generic equal-card grid is a failed architecture diagram unless the system genuinely has equal parallel units. Do not use repeated cards as a substitute for composition. Do not make the user do the layout work.
