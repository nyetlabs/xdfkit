package main

import (
	"bytes"
	"strings"
	"testing"

	"go.nyet.org/xdfkit/kp"
)

func TestLogConvertStart(t *testing.T) {
	var buf bytes.Buffer
	logConvertStart(&buf, "in.kp", nil, 0)
	if buf.Len() != 0 {
		t.Fatalf("verbose 0 wrote %q", buf.String())
	}
	data := make([]byte, 0x18)
	copy(data, "\x0b\x00\x00\x00WinOLS File")
	// headerId 839 (0x347) at 0x10
	data[0x10], data[0x11] = 0x47, 0x03
	logConvertStart(&buf, "in.kp", data, 1)
	got := buf.String()
	for _, want := range []string{
		"input: in.kp (24 bytes)",
		"detect: kp",
		"kp headerId=839",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestLogConvertErr(t *testing.T) {
	var buf bytes.Buffer
	pe := &kp.ParseError{
		Pos:        0x10,
		Path:       "project.maps[0].comment",
		InMapBlock: true,
		Msg:        "bad string length 99",
		ContextOff: 0x08,
		Context:    []byte("ABCDEFGHIJKLMNOP"),
	}
	logConvertErr(&buf, []byte("FILEHEAD"), pe, 0)
	if buf.Len() != 0 {
		t.Fatalf("verbose 0 wrote %q", buf.String())
	}
	logConvertErr(&buf, []byte("FILEHEAD"), pe, 1)
	got := buf.String()
	if !strings.Contains(got, "project.maps[0].comment") ||
		!strings.Contains(got, "inflated intern") {
		t.Fatalf("-v:\n%s", got)
	}
	if strings.Contains(got, "context @") {
		t.Fatalf("-v should not dump context:\n%s", got)
	}
	buf.Reset()
	logConvertErr(&buf, []byte("FILEHEAD"), pe, 2)
	got = buf.String()
	if !strings.Contains(got, "context @0x8") || !strings.Contains(got, "41 42 43 44") {
		t.Fatalf("-vv:\n%s", got)
	}
	if strings.Contains(got, "file head") {
		t.Fatalf("-vv should not dump file head:\n%s", got)
	}
	buf.Reset()
	logConvertErr(&buf, []byte("FILEHEAD"), pe, 3)
	got = buf.String()
	if !strings.Contains(got, "file head") || !strings.Contains(got, "46 49 4c 45") {
		t.Fatalf("-vvv:\n%s", got)
	}
}
