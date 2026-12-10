# CLAUDE.md

Paper Round, a server-rendered RSS reader in Go (chi, `html/template`, Postgres, goose) with a Vite/TypeScript frontend in `web/`.
Each package's doc comment says what it's for.

Package `web` embeds the built frontend: run `make assets` before `go build`, `go vet` or `go test`.

Never push to `main`, and open a PR only when asked; never put Claude session links in commits or PRs (a public repository).

## Agent skills

- Skills: `/plan`, `/build`, `/review`, `/explain`, `/retro` from grodier/agent-skills (start cloud sessions in the Personal projects environment with that repository selected)
- Check: `make check` (seconds when warm: format, vet, lint, migrations, commit messages, cached Go tests, and the frontend's and Worker's checks when they changed; set `RSS_TEST_DB_DSN` so database tests run). CI is the full gate: watch it after pushing and fix what fails
- Conventions: docs/conventions.md
- Tracker: GitHub issues (grodier/rss)
- Knowledge: docs/knowledge/ (GLOSSARY.md, adr/); older reasons are in docs/decisions.md
- Screenshots: none yet
- Tiers: `tier:auto`, `tier:glance`, `tier:review`

### Writing

Write for a busy reader on a phone. Lead with the outcome. Every sentence tells the reader
something they lack; cut the rest. Plain words over jargon; name the thing, not its category.
Skip what the diff, CI or the code already shows. Comments only on public API, and only to
say why. For PRs, issues, docs and explanations, load the `plain-language` skill.
