package driver

import "testing"

// A message offers what can be used as a sentence would, for any number.
func TestOrList(t *testing.T) {
	for _, tc := range []struct {
		list []string
		want string
	}{
		{nil, ""}, {[]string{"a"}, "a"}, {[]string{"a", "b"}, "a or b"},
		{[]string{"a", "b", "c"}, "a, b or c"},
	} {
		if got := OrList(tc.list); got != tc.want {
			t.Errorf("OrList(%q) = %q, want %q", tc.list, got, tc.want)
		}
	}
}
