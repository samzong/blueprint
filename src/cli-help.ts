
export const usage = `blueprint — agent-native web scaffolding

Usage:
  blueprint <command> [options]

Commands:
  create <preset> [directory]  Create a project from a preset
  check [target]                Validate generated output
  theme <subcommand>            Manage local user themes
  palette check <hex,...>       Screen chart colors numerically
  preview [target]              Preview locally
  export [target]               Export an architecture SVG or PNG
  deploy [target]               Publish to Cloudflare Workers
  credentials [target]          Show stored basic auth credentials
  list                          List managed projects
  skill install                 Install the bundled Agent Skill
  help [command]                Show help

Presets:
  architecture, pitch, briefing, archive, slides, progress
  html, prototype-lite, prototype-full, dossier

Global options:
  -v, --version  Show version
  -h, --help     Show help

Run 'blueprint <command> --help' for command options.`;

export const commandHelp: Record<string, string> = {
  palette: `Usage:
  blueprint palette check <hex,...> --mode <light|dark> [options]

Options:
  --kind <kind>     categorical (default), sequential, diverging, status, mark, text
  --surface <hex>   Opaque surface (default: white/light or #111827/dark)
  --json            Print complete numeric results
  -h, --help         Show help

Categorical/status: all pairs, normal + Machado 2009 protan/deutan/tritan.
Heuristic distance policy: OKLab >= 0.08; WCAG contrast: marks >= 3:1, text >= 4.5:1.
Sequential: adjacent stops + monotonic lightness; diverging: all pairs + arms.
Tritan simulation approximates tritanomaly, not tritanopia.
PASS means numeric screening only, not accessibility conformance.`,
  create: `Usage:
  blueprint create <preset> [directory] [options]

Presets:
  architecture, pitch, briefing, archive, slides
    Build one HTML file from authored source content
  progress
    Scaffold src/progress.json in an empty directory
    Recompile index.html from src/progress.json on each rerun
  html
    Create a standalone HTML artifact
  prototype-lite
    Create a single-file React prototype
  prototype-full, dossier
    Create a Vite project

Options:
  --output <file>  Output path for compiled presets
  --theme <id>     Apply a local user theme (html, prototype-lite, prototype-full)
  --no-theme       Create without a user theme (html, prototype-lite, prototype-full)
  -h, --help       Show this help`,
  theme: `Usage:
  blueprint theme <subcommand> [options]

Subcommands:
  list [--json]        List local user themes
  check [id] [--json]  Validate one theme or all user themes
  use <id>             Set the default user theme
  use --clear          Clear the default user theme

Options:
  --json               Print JSON for list or check
  --clear              Clear the default user theme
  -h, --help           Show this help`,
  export: `Usage:
  blueprint export [target] [options]

Arguments:
  target  Artifact name, entry file, or directory;
          omit to choose an Artifact

Options:
  --project <name>   Artifact name when target is omitted
  --format <format>  svg or png (default: svg)
  --output <file>    Export path (default: architecture.<format>)
  -h, --help         Show this help`,
  check: `Usage:
  blueprint check [target]

Arguments:
  target  Artifact name, entry file, or directory;
          omit to choose an Artifact

Options:
  --project <name>  Artifact name when target is omitted
  -h, --help        Show this help`,
  preview: `Usage:
  blueprint preview [target] [options]

Arguments:
  target  Artifact name, entry file, or directory;
          omit to choose an Artifact

Options:
  --project <name>  Artifact name when target is omitted
  --root <path>     Additional filesystem root
  --port <port>     Local port (default: auto-selected)
  --open            Open the preview in a browser
  -h, --help        Show this help`,
  deploy: `Usage:
  blueprint deploy [target] [options]

Arguments:
  target  Artifact name, entry file, HTML file, or directory;
          omit to choose an Artifact

Options:
  --project <name>          Artifact name when target is omitted
  --name <name>             Worker name (default: recorded or derived)
  --account <name-or-id>    Cloudflare account
  --protect                 Gate the site behind HTTP basic auth
  --public                  Publish without HTTP basic auth
  --rotate-credentials      Generate new basic auth credentials
  --no-track                Deploy an unmanaged directory without writing .blueprint.json
  --allow-repo              Allow deploying a directory that contains .git
  -h, --help                Show this help`,
  credentials: `Usage:
  blueprint credentials [target] [options]

Arguments:
  target  Artifact name, entry file, HTML file, or directory;
          omit to choose an Artifact

Options:
  --project <name>          Artifact name when target is omitted
  --name <name>             Worker name (default: recorded or derived)
  --account <account-id>    Cloudflare account ID when multiple match
  --json                    Print JSON
  -h, --help                Show this help`,
  list: `Usage:
  blueprint list [options]

Options:
  --root <path>  Scan root (default: .)
  --deployed     Show only deployed projects
  --json         Print JSON
  -h, --help     Show this help`,
  skill: `Usage:
  blueprint skill install [options]

Options:
  --scope <user|project>  Installation scope
  --agent <id>            Target agent; repeatable
                          claude-code, codex, cursor, antigravity, gemini-cli,
                          github-copilot, opencode, windsurf, '*'
  --dry-run               Preview changes
  -y, --yes               Skip confirmation
  --force                 Replace conflicting installation
  -h, --help              Show this help`,
};
