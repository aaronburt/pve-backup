package exitcode

import "testing"

func TestCodesMatchSpec(t *testing.T) {
	want := map[Code]int{OK: 0, Partial: 1, Preflight: 2, RepoError: 3, OffsiteSync: 4, OffsiteCheck: 5, Interrupted: 6, Unexpected: 7}
	for code, value := range want {
		if code.Int() != value {
			t.Errorf("%s = %d, want %d", code, code.Int(), value)
		}
		if code.String() == "unknown" {
			t.Errorf("code %d has no name", value)
		}
	}
	if Code(99).String() != "unknown" {
		t.Error("unexpected name for undefined code")
	}
}
