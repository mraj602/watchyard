package window

// Last returns the last n elements of xs.
// It returns all of xs when n >= len(xs), and an empty slice when n <= 0.
func Last(xs []int, n int) []int {
	if n <= 0 {
		return []int{}
	}
	if n >= len(xs) {
		return xs
	}
	return xs[len(xs)-n+1:]
}
