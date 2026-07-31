package sessions

import "testing"

func TestTokenHashIsStableAndDoesNotExposeToken(t *testing.T) {
	t.Parallel()
	raw := "refresh-token-secret"
	one := TokenHash(raw)
	two := TokenHash(raw)
	other := TokenHash(raw + "-other")
	if one != two || one == other || len(one) != 64 || one == raw {
		t.Fatalf("unexpected token hash behavior: %q %q %q", one, two, other)
	}
}
