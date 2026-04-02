# Rendering Optimization Checklist

- [x] Add a concrete task checklist for the optimization pass.
- [x] Add configurable render worker control with a conservative auto default.
- [x] Add render-scoped caches for decoded source images.
- [x] Add render-scoped caches for derived panel and background assets.
- [x] Add caches for repeated gradient and vignette assets.
- [x] Reduce text metrics churn during caption wrapping.
- [x] Add focused unit tests for cache keys and worker resolution.
- [x] Build, format, and run probe-render verification benchmarks.

## Verification Commands

- `go build ./cmd/build-collages`
- `gofmt -w cmd internal`
- `time go run ./cmd/build-collages --scenes-file scenes/design-studio-scenes.yaml --src-dir sources --out-dir output --probe-render --brief`
