package update

import "testing"

// A source build (`git describe --dirty`) is past its tag, not a pre-release of it.
func TestCompareSourceBuilds(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"v1.4.0-116-gc7d2ccc1", "1.4.0", 1},
		{"v1.4.0-dirty", "1.4.0", 1},
		{"v1.4.0-116-gc7d2ccc1-dirty", "v1.4.0-116-gc7d2ccc1", 1},
		{"v1.4.0-2-gabc1234", "v1.4.0-10-gabc1234", -1},
		{"v1.4.0-116-gc7d2ccc1", "1.4.1", -1},
		{"v1.5.0-rc.1-3-gabc1234", "1.5.0-rc.1", 1},
		{"v1.5.0-rc.1-3-gabc1234", "1.5.0", -1},
		{"1.5.0-rc.1", "1.5.0", -1},
	} {
		got, ok := CompareVersions(c.a, c.b)
		if !ok || got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, %v; want %d", c.a, c.b, got, ok, c.want)
		}
	}
}
