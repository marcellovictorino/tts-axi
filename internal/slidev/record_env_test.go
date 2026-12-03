package slidev

import "testing"

// Intent (review: deck code must not see the hosted voice's key): the
// recorder's environment drops the key and keeps the rest.
func TestWithoutEnvDropsOnlyTheNamedVariable(t *testing.T) {
	got := withoutEnv([]string{"PATH=/bin", "OPENROUTER_API_KEY=sk-secret", "OPENROUTER_API_KEY_EXTRA=keep", "HOME=/h"}, "OPENROUTER_API_KEY")
	want := []string{"PATH=/bin", "OPENROUTER_API_KEY_EXTRA=keep", "HOME=/h"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %v, want %v", got, want)
		}
	}
}
