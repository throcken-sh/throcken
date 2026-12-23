// SPDX-License-Identifier: Apache-2.0

package nectar

import "testing"

// A receipt written before the rename carries the old tool identity. It is
// still our own receipt, so it must not turn into a third-party one.
func TestOwnIdentReadsLegacy(t *testing.T) {
	cases := []struct {
		ident string
		want  bool
	}{
		{"throcken <throcken@localhost> / throcken <throcken@localhost>", true},
		{"waggle <waggle@localhost> / waggle <waggle@localhost>", true},
		{"waggle <waggle@localhost> / throcken <throcken@localhost>", false},
		{"someone <someone@example.test> / someone <someone@example.test>", false},
		{"", false},
	}
	for _, c := range cases {
		if got := ownIdent(c.ident); got != c.want {
			t.Errorf("ownIdent(%q) = %v, want %v", c.ident, got, c.want)
		}
	}
}
