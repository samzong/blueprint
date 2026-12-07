# Changelog

## [0.4.0-rc.1] (2026-12-07)

### BREAKING CHANGES

* bootstrap Blueprint v2 Go microkernel on v2 (#69)

### Features

* **htmlkit:** add zero-alloc html/css validator and wazero svg rasterizer (#71)
* **delivery:** add sse live-reload preview and cloudflare direct upload (#70)
* **workspace:** add workspace boundary, palette screening, and universal themes (#72)
* **presets:** add archive, architecture, and progress presets (#74)
* **presets:** add open-aesthetics slides, pitch, and briefing presets (#75)
* **bundler:** add zero-node esbuild tsx compiler and utility css emitter (#73)
* **presets:** add zero-node html, prototype, and dossier presets (#76)
* **cli:** wire full v2 cli commands and charm v2 tui workbench (#78)
* **cli:** support zero-manifest direct preview for HTML, TSX, and Markdown (#87)
* **deploy:** add deploy --rm/undeploy, Cloudflare OAuth PKCE, and clipboard URL copy (#88)
* **cli:** streamline v2 command surface and canonical preset aliases (#89)
* **tui:** unify Charm fang/v2 visual palette across workbench, list, and deploy (#92)

### Fixes

* **tui:** bind enter to preview, detect artifact themes, and keep legacy previews working (#80)
* **deploy:** stream live deploy progress and reuse resolved Cloudflare account (#81)
* **tui:** unify workbench, target picker, and list projection (#85)
* **tui:** simplify workbench layout, list columns, and preview exit (#86)
* **archive:** restore Win98 retro web default styling (#90)
* **cli:** expose theme command in top-level help (#93)
* **v2:** reject raw TSX targets, preserve legacy deploy records, and migrate flow acceptance (#96)
* **ci:** enforce fail-closed non-localization CJK check (#101)

### Performance

* **workspace:** replace O(N*depth) scanner with parent-FD os.Root DFS and rebuildable project index (#91)

### Refactors

* **deploy:** remove Wrangler CLI fallback (#82)
* **v2:** use Tailwind v4 CDN, esm.sh importmap, and harden v2 (#94)
* **v2:** remove prototype and dossier presets and in-process TSX bundler (#95)
* **v2:** remove progress preset and retain legacy manifest readability (#97)
* **v2:** decouple default styles and harden user theme workflow (#99)

### Documentation

* **skill:** update open-aesthetics skill, goreleaser, and npm launcher (#77)

## [0.3.0] (2026-12-03)

### Features

* **cli:** filter blueprint list to deployed projects (#45)
* **themes:** support STYLE.md user themes for html (#46)
* **cli:** support unmanaged HTML preview, deploy, and 0600 credentials (#47)
* **slides:** add paper-mint theme and guidance-first composition (#48)
* **cli:** add bp alias and improve skill installation (#50)
* **deploy:** preserve protection and improve Wrangler guidance (#52)
* **preview:** add built-in server fallback and browser launch (#57)
* **cli:** support prototype user themes and cli ergonomics (#64)

### Fixes

* **create:** guide source setup and validate before writing (#51)
* **presets:** improve archive rendering and PNG fonts (#53)
* **cli:** resolve preset, preview, deploy, and install UX seams (#59)
* **ux:** improve dark slides and guard CLI inputs (#61)
* **presets:** validate source freshness and archive inputs (#63)
* **deploy:** retain credentials and improve Wrangler trust (#62)
* **ux:** hide private preview dotfiles and allow wildcard skill dry-run (#65)

### Documentation

* **onboarding:** sync Skill and first-use guidance (#58)
## [0.2.0] (2026-11-25)

### Features

* **progress:** add compact owner progress pages (#31)
* **archive:** add source links and agent exports (#32)
* **html:** add default workbench visual baseline (#39)

### Fixes

* **skill:** compute rendered contrast pairs instead of spot checks (#37)
* **skill:** enforce multi-tab workbench chrome and typography in html baseline (#40)
* **html:** decouple workbench craft baseline from fixed layout (#41)
* **release:** align SemVer gates and release channels (#43)

### Documentation

* **skill:** use ego-browser for browser verification (#33)
* **skill:** require rendered acceptance for html and prototypes (#34)
* **skill:** make rendered acceptance browser-tool neutral (#36)
* **skill:** separate disposable scratch from owner artifacts (#38)
## [0.1.7] (2026-10-15)

### Features

* **deploy:** add --protect basic-auth gate for published Workers (#22)
* **architecture:** add direct diagram workflow (#23)
* **html:** manage unthemed standalone HTML artifacts (#25)
* **charts:** add authoring toolkit and palette screening (#29)

### Fixes

* **deploy:** enforce preview-safe Worker names (#27)

### Refactors

* **html:** reuse scaffold lifecycle for the html preset (#26)

### Documentation

* **charts:** add copyable dashboard and color binding patterns (#30)
## [0.1.6] (2026-08-07)

### Features

* **presets:** enforce presentation capacity budgets (#17)
* **cli:** resolve bare Artifact names and document terminology (#18)
* **catalog:** add design curation workflow (#19)

### Fixes

* **release:** allow npm publish retry

### Documentation

* **architecture:** add live system boundary diagram (#20)
## [0.1.5] (2026-08-04)

### Features

* **presets:** ship dossier evidence dashboard and distinct prototype-full (#8)
* **dossier:** support adaptive research layouts (#9)
* **slides:** add Reveal.js presentation preset (#10)
* **briefing:** improve portable deck output (#11)
* **briefing:** hash-synced slides, auto preview port, upgrade skill (#12)
* **cli:** interactive project and account selection (#14)

### Fixes

* **deploy:** resolve managed project by name from cwd
* **cli:** separate project selection from worker naming (#15)

### Documentation

* sync usage and prototype guidance (#13)
## [0.1.3] (2026-07-29)

### Features

* **presets:** harden production blueprint output (#7)

### Documentation

* **readme:** add showcase screenshots and agent install prompt
* **readme:** link Mosoo showcase to GitHub repo
## [0.1.2] (2026-07-28)

### Features

* **preview:** route managed Vite projects through pnpm dev (#6)
## [0.1.1] (2026-07-28)

### Features

* **check:** enforce preset contracts for managed projects (#3)

### Fixes

* **deploy:** publish only assets and harden fragment checks (#4)
* **cli:** harden URL checks, preview errors, and archive links (#5)
* **security:** close URL attribute gaps in fragment validation
* **deploy:** reject targets that are not the project entry

### Refactors

* consolidate CLI entry and shared deck styles

### Documentation

* **readme:** document homebrew install path
## [0.1.0] (2026-07-28)

### Features

* introduce blueprint CLI, presets, and bundled skill
* add deploy command for Cloudflare Workers static assets
* add project identity, list command, and deploy recording
* **archive:** add searchable single-file markdown preset (#1)

### Fixes

* **ci:** install packed release from local path

### Refactors

* **skill:** reorganize presets and themes under references (#2)
