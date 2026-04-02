# Repository Guidelines

## Project Structure & Module Organization
`cmd/build-collages` contains the CLI entrypoint. Core logic lives under `internal/`: `config` parses flags and YAML, `allocate` assigns source images, `validate` checks scene definitions, `canvas` resolves output sizes, `render` builds final composites, and `log` handles CLI output. Scene definitions live in `scenes/*.yaml`, source artwork lives in `sources/`, generated renders belong in `output/`, and `reference/` holds the legacy shell implementation and sample assets for comparison only.

## Build, Test, and Development Commands
Use Go tooling from the repo root:

- `go run ./cmd/build-collages --scenes-file scenes/classic-scenes.yaml --src-dir sources --out-dir output --validate-only --brief`
  Validates configuration and scene geometry without rendering.
- `go run ./cmd/build-collages --scenes-file scenes/design-studio-scenes.yaml --src-dir sources --out-dir output --probe-render --brief`
  Produces a fast preview pass.
- `go build ./cmd/build-collages`
  Builds the CLI binary.
- `go test ./...`
  Runs the test suite when tests are present.
- `gofmt -w cmd internal`
  Applies standard Go formatting.

This project uses `gopkg.in/gographics/imagick.v3`, so local builds require ImageMagick/MagickWand development libraries in addition to Go.

## Coding Style & Naming Conventions
Follow `gofmt` output exactly; Go uses tabs for indentation. Keep packages focused and internal APIs small. Use lowercase package names, exported identifiers only when a symbol must cross package boundaries, and descriptive file names such as `flags.go`, `allocate.go`, or `background.go`. Prefer explicit error returns over panic, and keep CLI/config precedence comments accurate when changing flag behavior.

## Testing Guidelines
There are currently no `*_test.go` files. New tests should use Go’s `testing` package, live next to the code they cover, and use table-driven cases for validation, config resolution, and allocation rules. Run `go test ./...` before opening a PR. For rendering changes, include at least one reproducible CLI validation or probe-render command in the PR description.

## Commit & Pull Request Guidelines
The repository has no existing commit history, so use short imperative commit subjects such as `add scene file validation` or `fix background wash blending`. Keep commits scoped to one concern. PRs should explain the behavioral change, list verification commands run, note required dependencies or env vars, and include sample output paths or screenshots when render output changes.
