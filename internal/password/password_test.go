package password

import (
	"strings"
	"testing"
)

func TestNew(t *testing.T) {
	s, err := New("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s, "pbkdf2-sha256:600000:") {
		t.Errorf("got %s", s)
	}
	h, err := Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	for pw, want := range map[string]bool{"correct horse": true, "correct horsf": false, "": false} {
		if got, err := h.Verify(pw); got != want || err != nil {
			t.Errorf("Verify(%q) = %v, %v", pw, got, err)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	salt, key := strings.Repeat("A", 22), strings.Repeat("A", 43)
	if _, err := Parse("pbkdf2-sha256:1:" + salt + ":" + key); err != nil {
		t.Fatal("the cases below must differ from a good hash:", err)
	}
	for _, s := range []string{
		"",
		"secret",
		"pbkdf2-sha256:1:" + salt,
		"pbkdf2-sha256:1:" + salt + ":" + key + ":",
		"pbkdf2-sha512:1:" + salt + ":" + key,
		"pbkdf2-sha256:0:" + salt + ":" + key,
		"pbkdf2-sha256:x:" + salt + ":" + key,
		"pbkdf2-sha256:1::" + key,
		"pbkdf2-sha256:1:" + salt + ":",
		"pbkdf2-sha256:1:" + salt + ":" + key[:40],
		"pbkdf2-sha256:1:" + salt + ":" + key[:42] + "+",
	} {
		if _, err := Parse(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
