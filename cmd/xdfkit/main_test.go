package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.nyet.org/xdfkit/api"
	"go.nyet.org/xdfkit/canon"
)

// TestParse: one hyphen is for single-letter options, long options take two,
// and options may follow the files.
func TestParse(t *testing.T) {
	for _, s := range []struct {
		args, pos, refs []string
		format          string
		force           bool
		err             string
	}{
		{args: []string{"-force", "a"}, err: "--force"},
		{args: []string{"-format=xdf", "a"}, err: "--format"},
		{args: []string{"-version"}, err: "--version"},
		{args: []string{"-help"}, err: "--help"},
		{args: []string{"--force", "a", "b"}, pos: []string{"a", "b"}, force: true},
		{args: []string{"-fxdf", "a"}, pos: []string{"a"}, format: "xdf"},
		{args: []string{"a", "-f", "xdf", "b", "--force"}, pos: []string{"a", "b"}, format: "xdf", force: true},
		{args: []string{"--format", "kp", "-r", "x", "--ref", "y", "a"}, pos: []string{"a"}, format: "kp", refs: []string{"x", "y"}},
		{args: []string{"-", "--", "-force"}, pos: []string{"-", "-force"}},
	} {
		fs := newFlags("test", syntax)
		format := fs.StringP("format", "f", "", "")
		force := fs.Bool("force", false, "")
		refs := fs.StringArrayP("ref", "r", nil, "")
		pos, err := parse(fs, s.args)
		if s.err != "" {
			if err == nil || !strings.Contains(err.Error(), s.err) {
				t.Errorf("%q: error %v, want one naming %s", s.args, err, s.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", s.args, err)
			continue
		}
		if !slices.Equal(pos, s.pos) || *format != s.format || *force != s.force || !slices.Equal(*refs, s.refs) {
			t.Errorf("%q: pos %q format %q force %v refs %q, want %q %q %v %q", s.args, pos, *format, *force, *refs, s.pos, s.format, s.force, s.refs)
		}
	}
}

// TestDispatchHelp: top-level help is the syntax; a command's help is its
// own text, shown for --help or help. A wrong invocation prints the reason
// and the synopsis.
func TestDispatchHelp(t *testing.T) {
	if strings.Contains(syntax, "is detected") || strings.Contains(syntax, "path = value") {
		t.Fatal("top-level help includes a command's explanation")
	}
	for _, s := range []struct {
		args []string
		text string
		err  error
	}{
		{nil, syntax, errUsage},
		{[]string{"--help"}, syntax, nil},
		{[]string{"-h"}, syntax, nil},
		{[]string{"help"}, syntax, nil},
		{[]string{"in.kp", "--help"}, syntax, nil},
		{[]string{"-f", "xdf"}, usageText(synConvert, "missing input file"), errUsage},
		{[]string{"convert"}, usageText(synConvert, "missing input file"), errUsage},
		{[]string{"convert", "a", "b", "c"}, usageText(synConvert, "too many arguments"), errUsage},
		{[]string{"convert", "--help"}, helpConvert, nil},
		{[]string{"help", "convert"}, helpConvert, nil},
		{[]string{"lint"}, usageText(synLint, "missing -i image"), errUsage},
		{[]string{"lint", "help"}, helpLint, nil},
		{[]string{"lint", "--help"}, helpLint, nil},
		{[]string{"lint", "-h"}, helpLint, nil},
		{[]string{"help", "fix"}, helpFix, nil},
		{[]string{"verify"}, usageText(synVerify, "missing file"), errUsage},
		{[]string{"merge", "only.json"}, usageText(synMerge, "missing incoming file"), errUsage},
		{[]string{"diff", "a"}, usageText(synDiff, "need two files"), errUsage},
		{[]string{"kpdiff", "a", "b", "c"}, usageText(synKpdiff, "too many files"), errUsage},
		{[]string{"version", "help"}, helpVersion, nil},
		{[]string{"help", "kp2xdf"}, aliasHelp("kp2xdf"), nil},
		{[]string{"help", "json2kp"}, aliasHelp("json2kp"), nil},
	} {
		var err error
		got := captureStderr(t, func() { err = dispatch(s.args) })
		if !errors.Is(err, s.err) || got != s.text {
			t.Errorf("%q: error %v, help\n%s\nwant error %v, help\n%s", s.args, err, got, s.err, s.text)
		}
	}
	var err error
	got := captureStderr(t, func() { err = dispatch([]string{"help", "nope"}) })
	if !errors.Is(err, errUsage) || !strings.Contains(got, "unknown command \"nope\"") || !strings.Contains(got, syntax) {
		t.Errorf("unknown: %v\n%s", err, got)
	}
	if !strings.Contains(aliasHelp("json2kp"), "defaults") || strings.Contains(aliasHelp("kp2json"), "--write-meta") {
		t.Error("alias help is not specific to the converter")
	}
	for _, args := range [][]string{{"version"}, {"--version"}} {
		var err error
		out := captureStdout(t, func() { err = dispatch(args) })
		if err != nil || out != api.Version+"\n" {
			t.Errorf("%q: %v %q", args, err, out)
		}
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	return captureFD(t, &os.Stderr, fn)
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	return captureFD(t, &os.Stdout, fn)
}

func captureFD(t *testing.T, fd **os.File, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := *fd
	*fd = w
	defer func() { *fd = old }()
	fn()
	w.Close()
	*fd = old
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestVerifyStatus(t *testing.T) {
	js, err := canon.MarshalStamped(struct {
		N int `json:"n"`
	}{1}, "test")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	clean := filepath.Join(dir, "clean.json")
	if err := os.WriteFile(clean, js, 0o644); err != nil {
		t.Fatal(err)
	}
	edited := filepath.Join(dir, "edited.json")
	if err := os.WriteFile(edited, bytes.Replace(js, []byte(`"n": 1`), []byte(`"n": 2`), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := captureVerify(t, "--status", clean); got != "clean\n" {
		t.Errorf("clean: %q", got)
	}
	if got := captureVerify(t, "--status", edited); got != "edited\n" {
		t.Errorf("edited: %q", got)
	}
	if got := captureVerify(t, clean); !strings.HasPrefix(got, clean+": clean (") {
		t.Errorf("report: %q", got)
	}
}

func captureVerify(t *testing.T, args ...string) string {
	t.Helper()
	var err error
	got := captureStdout(t, func() { err = verify(args) })
	if err != nil {
		t.Fatal(err)
	}
	return got
}
