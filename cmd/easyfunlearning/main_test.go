package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/f1code/easyfunlearning/internal/password"
)

func TestHashPassword(t *testing.T) {
	for _, in := range []string{"pass word", "pass word\n", "pass word\r\nnext line\n"} {
		var out strings.Builder
		if err := hashPassword(strings.NewReader(in), &out); err != nil {
			t.Fatal(err)
		}
		h, err := password.Parse(strings.TrimSuffix(out.String(), "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := h.Verify("pass word"); !ok || err != nil {
			t.Errorf("input %q: the hash doesn't verify: %v", in, err)
		}
	}
	var out strings.Builder
	if err := hashPassword(strings.NewReader("\n"), &out); err == nil || out.Len() > 0 {
		t.Errorf("empty password: got %v, printed %q", err, out.String())
	}
}

// The first setup makes the hash before any setting exists.
func TestHashPasswordNeedsNoSettings(t *testing.T) {
	for _, name := range []string{"EFL_API_TOKEN", "EFL_ADMIN_HASH", "EFL_SESSION_KEY"} {
		t.Setenv(name, "")
	}
	in, inWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	outReader, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer outReader.Close()
	if _, err := inWriter.WriteString("pass word\n"); err != nil {
		t.Fatal(err)
	}
	inWriter.Close()

	args, stdin, stdout := os.Args, os.Stdin, os.Stdout
	defer func() { os.Args, os.Stdin, os.Stdout = args, stdin, stdout }()
	os.Args, os.Stdin, os.Stdout = []string{"easyfunlearning", "hash-password"}, in, out
	main()
	out.Close()

	got, err := io.ReadAll(outReader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := password.Parse(strings.TrimSpace(string(got))); err != nil {
		t.Errorf("printed %q: %v", got, err)
	}
}
