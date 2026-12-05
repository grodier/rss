// Package lint holds no code: its tests check the repository's conventions
// that no linter can, because they span files a linter doesn't read
// (templates, go.mod and package.json) or need a Go AST check a pattern can't
// express (template.HTML conversions). Conventions a linter can check are in
// .golangci.yml, staticcheck.conf, and web/'s oxlint and Stylelint configs.
// Each failure message says what to do instead.
package lint
