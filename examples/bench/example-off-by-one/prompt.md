Fix the off-by-one bug in `Last` in `window.go` so that `go test ./...` passes.

`Last(xs, n)` should return the last `n` elements of `xs`, all of `xs` when `n >= len(xs)`, and an empty slice when `n <= 0`.

Do not edit `window_test.go`.
