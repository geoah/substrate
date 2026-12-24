package machine

import "testing"

func TestToken(t *testing.T) {
	token := NewToken("repo", "a/builder")
	repository, provider, ok := ParseToken(token)
	if !ok || repository != "repo" || provider != "a/builder" {
		t.Fatalf("read %q, %q, %t", repository, provider, ok)
	}
	if token == NewToken("repo", "a/builder") || TokenHash(token) == TokenHash(token+"x") {
		t.Fatal("tokens repeat")
	}
	// Every token that is made can be read, whatever bytes its secret has.
	for range 1000 {
		if token := NewToken("repo", "builder"); !readable(token) {
			t.Fatalf("cannot read %q", token)
		}
	}
	if readable(NewToken("re\x00po", "builder")) || readable(NewToken("repo", "bui\x00lder")) {
		t.Error("read a name with a zero byte")
	}
	for _, bad := range []string{"", "sbm_", token[4:], token + ".x", token[:len(token)-4], "sbm_..", "sbt_" + token[4:]} {
		if _, _, ok := ParseToken(bad); ok {
			t.Errorf("read %q", bad)
		}
	}
}

func readable(token string) bool {
	_, _, ok := ParseToken(token)
	return ok
}
