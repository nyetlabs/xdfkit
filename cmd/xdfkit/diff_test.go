package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestDiffCmd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Chdir(t.TempDir())
	run := func(args ...string) {
		t.Helper()
		if _, err := git(nil, append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, addr string) {
		t.Helper()
		doc := `{"schema": "xdfkit-model/1", "objects": [{"id": "A", "shape": "value", "address": "` + addr + `", "rows": 1, "cols": 1, "data": {"bits": 8}, "value": {"precision": 0}}]}` + "\n"
		if err := os.WriteFile(name, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string, args ...string) {
		t.Helper()
		var err error
		got := captureStdout(t, func() { err = dispatch(append([]string{"diff"}, args...)) })
		if err != nil || !strings.Contains(got, want) {
			t.Errorf("%q: %v\n%s\nwant %s", args, err, got, want)
		}
	}
	run("init", "-q")
	write("a.json", "0x10")
	write("b.json", "0x20")
	os.WriteFile("other.json", []byte(`{"x": 1}`), 0o644)
	run("add", ".")
	run("commit", "-qm", "one")

	const moved = "~ A  address: 0x10 -> 0x20\n"
	check(moved, "a.json", "b.json")
	check("p  ~1\n"+moved, "--ext-diff", "d/p.json", "a.json", "0", "100644", "b.json", "0", "100644")
	check("p -> q  ~1", "--ext-diff", "p.json", "a.json", "0", "100644", "b.json", "0", "100644", "q.json", "rename")
	check("p  new definition", "--ext-diff", "p.json", "/dev/null", "0", ".", "b.json", "0", "100644")

	write("a.json", "0x20")
	write("c.json", "0x30")
	os.WriteFile("other.json", []byte(`{"x": 2}`), 0o644)
	check("2 files  ~1\n\na  ~1\n"+moved+"\nc  new definition, 1 maps\n", "--git")
	run("add", ".")
	run("commit", "-qm", "two")
	check("a  ~1\n"+moved, "--git", "HEAD~1", "HEAD", "--", "a.json")

	os.WriteFile("a.json", []byte(`{"schema": "xdfkit-model/1", "retired": 1}`), 0o644)
	check("retired", "--git")
	check("unknown field", "--ext-diff", "a.json", "a.json", "0", "100644", "b.json", "0", "100644")
}
