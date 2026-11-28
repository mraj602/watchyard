package window

import (
	"slices"
	"testing"
)

func TestLast(t *testing.T) {
	cases := []struct {
		name string
		xs   []int
		n    int
		want []int
	}{
		{
			name: "last three",
			xs:   []int{1, 2, 3, 4, 5},
			n:    3,
			want: []int{3, 4, 5},
		},
		{
			name: "last one",
			xs:   []int{1, 2, 3},
			n:    1,
			want: []int{3},
		},
		{
			name: "exact length",
			xs:   []int{1, 2, 3},
			n:    3,
			want: []int{1, 2, 3},
		},
		{
			name: "n exceeds length",
			xs:   []int{1, 2, 3},
			n:    5,
			want: []int{1, 2, 3},
		},
		{
			name: "zero n",
			xs:   []int{1, 2, 3},
			n:    0,
			want: []int{},
		},
		{
			name: "negative n",
			xs:   []int{1, 2, 3},
			n:    -2,
			want: []int{},
		},
		{
			name: "empty input",
			xs:   nil,
			n:    2,
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Last(tc.xs, tc.n)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("Last(%v, %d) = %v, want %v", tc.xs, tc.n, got, tc.want)
			}
		})
	}
}
