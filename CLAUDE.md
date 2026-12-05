# CLAUDE.md

Paper Round, a server-rendered RSS reader in Go (chi, `html/template`, Postgres, goose) with a Vite/TypeScript frontend in `web/`.
Each package's doc comment says what it's for.

Package `web` embeds the built frontend: run `make assets` before `go build`, `go vet` or `go test`.
Before finishing, all must pass: `gofmt -l $(git ls-files '*.go')` (prints nothing), `go vet ./...`, `go tool staticcheck ./...`, `make lint/go`, `go test ./...`, and after changing `web/` (or `infra/email-worker/`), that project's `npm run typecheck`, `format:check`, `lint` and `test`.

Never push to `main`, and open a PR only when asked; never put Claude session links in commits or PRs (a public repository).
