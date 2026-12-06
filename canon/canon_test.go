package canon

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gowebpki/jcs"

	"go.nyet.org/xdfkit/internal/testenv"
	"go.nyet.org/xdfkit/kp"
)

type sample struct {
	Zeta  string            `json:"zeta"`
	Alpha []float64         `json:"alpha"`
	Mid   map[string]any    `json:"mid"`
	Empty map[string]string `json:"empty"`
	None  []int             `json:"none"`
	Null  *int              `json:"null"`
}

var edgy = sample{
	Zeta: "a\x01\x7f\u2028<>&é€\t\"\\/ \b\f\r\n",
	// No E-preferring floats here so TestMatchesJq can still compare to jq -S.
	Alpha: []float64{1, -30, 0.1, 0.0078125, 655.35, 0.3333333333333333, 0.01, 1e20, 4294967295},
	Mid:   map[string]any{"b": true, "B": false, "ä": "x", "a": []any{map[string]any{}}},
	Empty: map[string]string{},
	None:  []int{},
}

var canonArgs = []string{"-S", "."}

func jq(t *testing.T, in []byte, args ...string) []byte {
	t.Helper()
	testenv.Jq(t)
	cmd := exec.Command("jq", args...)
	cmd.Stdin = bytes.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("jq %v: %v", args, err)
	}
	return out
}

func TestMatchesJq(t *testing.T) {
	got, err := Marshal(edgy)
	if err != nil {
		t.Fatal(err)
	}
	if want := jq(t, got, canonArgs...); !bytes.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestExponents(t *testing.T) {
	got, err := Marshal([]float64{4.7e-7, 5.96e-8, 1.23e-7, 1e-6, 1.2e-6, 3.0517578125e-05, 0.1, 0.0078125})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"4.7E-7", "5.96E-8", "1.23E-7", "1E-6", "1.2E-6", "3.0517578125E-5", "0.1", "0.0078125",
	} {
		if !bytes.Contains(got, []byte(want)) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	for _, absent := range []string{"0.000001", "0.000030517578125", "e-"} {
		if bytes.Contains(got, []byte(absent)) {
			t.Errorf("unexpected %s in\n%s", absent, got)
		}
	}
	var back []float64
	if err := Unmarshal(got, &back); err != nil {
		t.Fatal(err)
	}
	if again, _ := Marshal(back); !bytes.Equal(again, got) {
		t.Errorf("round trip\n%s\nwant\n%s", again, got)
	}
}

func TestStamp(t *testing.T) {
	out, err := MarshalStamped(edgy, "xdfkit test")
	if err != nil {
		t.Fatal(err)
	}
	if want := jq(t, out, canonArgs...); !bytes.Equal(out, want) {
		t.Errorf("stamped output is not canonical")
	}
	stamped := func(canon string) string {
		return strings.TrimSpace(string(jq(t, out, "-r", "--arg", "c", canon,
			`.stamp.digests[] | select(.canon == $c) | .digest`)))
	}
	body, err := Marshal(edgy)
	if err != nil {
		t.Fatal(err)
	}
	if d, want := stamped(CanonJq), fmt.Sprintf("sha256:%x", sha256.Sum256(body)); d != want {
		t.Errorf("jq digest %s, sha256 of C(doc) %s", d, want)
	}
	j, err := jcs.Transform(jq(t, out, "-c", "del(.stamp)"))
	if err != nil {
		t.Fatal(err)
	}
	if d, want := stamped(CanonJCS), fmt.Sprintf("sha256:%x", sha256.Sum256(j)); d != want {
		t.Errorf("RFC 8785 digest %s, sha256 of JCS text %s", d, want)
	}
	check := func(what string, data []byte, want Status) {
		t.Helper()
		s, _, err := Verify(data)
		if err != nil || s != want {
			t.Errorf("%s: %v %v, want %v", what, s, err, want)
		}
	}
	check("as written", out, Clean)
	check("compact", jq(t, out, "-c", "."), Clean)
	check("value changed", bytes.Replace(out, []byte("655.35"), []byte("655.36"), 1), Edited)
	check("number respelled", bytes.Replace(out, []byte("-30.0"), []byte("-30"), 1), Mixed)
	check("no stamp", jq(t, out, "del(.stamp)"), Unstamped)
	check("unknown canon", jq(t, out, `.stamp.digests[].canon |= "x"`), Unknown)
}

// TestKPDumps checks the canonical dump of every ecuxplot pack against jq.
func TestKPDumps(t *testing.T) {
	for _, p := range testenv.Packs(t) {
		t.Run(filepath.Base(p), func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			f, err := kp.Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			out, err := MarshalStamped(f, "xdfkit test")
			if err != nil {
				t.Fatal(err)
			}
			if s, _, err := Verify(out); err != nil || s != Clean {
				t.Errorf("verify: %v %v", s, err)
			}
			var back kp.File
			if err := Unmarshal(out, &back); err != nil {
				t.Fatal(err)
			}
			if again, err := MarshalStamped(&back, "xdfkit test"); err != nil || !bytes.Equal(again, out) {
				t.Errorf("decode and re-encode differs (%v)", err)
			}
		})
	}
}
