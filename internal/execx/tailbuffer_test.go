package execx

import "testing"

func TestTailBufferKeepsNewestBytes(t *testing.T) {
	cases := []struct {
		name          string
		writes        []string
		wantData      string
		wantTruncated bool
	}{
		{"fits", []string{"ab", "cd"}, "abcd", false},
		{"exact single write", []string{"abcde"}, "abcde", false},
		{"overflow across writes", []string{"abc", "def"}, "bcdef", true},
		{"single oversized write", []string{"abcdefgh"}, "defgh", true},
		{"exact write after data", []string{"x", "abcde"}, "abcde", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := NewTailBuffer(5)
			for _, w := range tc.writes {
				if n, err := b.Write([]byte(w)); err != nil || n != len(w) {
					t.Fatalf("write %q: n=%d err=%v", w, n, err)
				}
			}
			if string(b.Bytes()) != tc.wantData || b.Truncated() != tc.wantTruncated {
				t.Fatalf("got %q truncated=%v, want %q truncated=%v", b.Bytes(), b.Truncated(), tc.wantData, tc.wantTruncated)
			}
		})
	}
}
