# Preset: prototype

Use this contract for clickable concepts, interaction models, mode switching, and interactive demos.

- `prototype-lite`: single-entry React prototype compiled into one portable `index.html`.
- `prototype-full`: multi-file React and TypeScript application for multiple views or sustained iteration.

Both Presets compile TSX in-process inside the `blueprint` binary using embedded `esbuild`, a browser `importmap` via `esm.sh` for React 19 and bare npm packages (such as `lucide-react` or `recharts`), and the official Tailwind v4 browser runtime (`@tailwindcss/browser@4`) with `@theme inline` `--bp-*` tokens.
Neither Preset requires `node_modules`, `pnpm`, `npm`, `vite`, or `@babel/standalone`.
If you explicitly install third-party packages into a local `node_modules/` directory, local packages take precedence over the `importmap`.

## Complete the reviewed flow

Choose the flow that answers the review question.
Implement its relevant failure and recovery through to a visible result.
The number of modes does not establish completeness.
Do not add unrelated states or require a fixed state checklist.
Use realistic input, labels, explanations, and results for the selected flow.

For example, a save review needs this sequence:

1. Edit realistic input and submit it with the keyboard.
2. Show that saving is in progress and prevent duplicate submissions while it is pending.
3. Trigger a reproducible simulated failure. Keep the entered values and explain the next action.
4. Move focus to the error summary or affected input. Associate field errors with their inputs when applicable.
5. Retry from that state without re-entering valid input.
6. Show success with the saved values and announce the result.

Use native controls with accessible names, associated labels, visible focus, and logical Tab order.
Support pointer and keyboard operation for the same flow.
Keep interactive controls at least 44px tall with narrow-screen wrapping.
If the flow includes a dialog, move focus into it, support Escape, and restore focus to its trigger after closing.
Keep status text available to assistive technology through an appropriate live region or alert.
Do not let replacing a result panel strand focus on `BODY`.

Label simulated effects where the reviewer encounters them.
State where the real product must take over, such as service persistence, authentication, permission checks, or sending an approval.
Explain any omitted behavior that limits the review question, and do not imply that a local success saved production data.

## prototype-lite

```bash
blueprint create prototype-lite <output> [--theme <id> | --no-theme]
blueprint check <output>
blueprint preview <output> --open
```

`create` scaffolds `src/App.tsx` and `src/style.css` and builds the bundled `index.html`.
Edit `src/App.tsx` and `src/style.css`, then rerun `blueprint create prototype-lite <output>` to rebuild `index.html` and refresh the source digest.
When `.blueprint.json` records a user `theme` and `blueprint check` passes, follow `<output>/.blueprint/theme/STYLE.md` and override `--bp-*` tokens in `src/style.css`.
Copy or inline any rendered `brand.logo` under `src/` instead of referencing hidden `.blueprint/theme/` paths.
Move to `prototype-full` when the code needs multiple modules or separate data files.

## prototype-full

```bash
blueprint create prototype-full <output> [--theme <id> | --no-theme]
blueprint check <output>
blueprint preview <output> --open
```

`create` scaffolds `index.html`, `src/main.tsx`, `src/App.tsx`, `src/data/content.ts`, and `src/style.css`.
Edit the source files directly.
`blueprint create`, `blueprint check`, `blueprint preview`, and `blueprint deploy` compile and stage `src/main.tsx` and `src/style.css` in-process with zero `node_modules`.
The bundled shell emits a browser `importmap` (`esm.sh` with `?external=react,react-dom` to preserve a single React 19 instance), loads `@tailwindcss/browser@4` with an `@theme inline` bridge for `--bp-*` tokens (`--bp-bg`, `--bp-surface`, `--bp-fg`, `--bp-muted`, `--bp-border`, `--bp-accent`, `--bp-font-sans`, `--bp-font-mono`, `--bp-radius`), and places starter resets in `@layer base` before `src/style.css`, so all Tailwind v4 utilities (`bg-bp-accent`, `text-bp-muted`, gradients, variants, dark mode, arbitrary values) and custom CSS rules work without `!important`.
When `.blueprint.json` records a user `theme` and `blueprint check` passes, follow `<output>/.blueprint/theme/STYLE.md` and place any rendered `brand.logo` under `public/` or inline SVG instead of referencing `.blueprint/theme/`.
Keep state local and add routing only for real multiple pages.

## Acceptance

Complete [rendered acceptance](rendered-acceptance.md) before delivery for either prototype Preset.
Follow the host environment's browser instructions and use its browser automation for the procedure.
At wide and narrow widths, trigger the failure and finish recovery in the actual browser.
Record input retention, error focus, the retry result, and the visible real-product boundary.
Inspect screenshots of the initial, failed, and recovered views because functional clicks alone do not prove visual acceptance.
