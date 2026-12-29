package lint

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.nyet.org/xdfkit/internal/corpus"
	"go.nyet.org/xdfkit/internal/testenv"
	"go.nyet.org/xdfkit/kp"
)

// want counts map axes per rule, from the prototype run on ecuxplot's data
// (the archived packs, with OEM images from the corpus)
// (keyed by map ID and axis, as the prototype did). MP01, which the prototype
// lacked, counts map IDs with a stale end address. MP02 counts maps named by
// an overlap. RC01, which it lacked too, counts maps and axes at odd
// addresses, and takes over the prototype's DS03
// and XR01 on KFFRMIN X and LAMFA X (8D0907551G, 4Z7907551R), XR01 on LAMFA X
// (06A906032HS, 8N0906018CB) and on KFMLDMN Y (4D1907558). RC02 finds
// nothing in these packs; RC03 finds 98 confirmed and 10 unused tables. 8D0907558M's DS02 and AX01 differ: the prototype read
// "subtract" axes as forward sums, and six axes that are increasing that way
// but negative as WinOLS reads them are AX01 here. AX01 counts a previous
// byte only when it is a plausible count or the axis declares a header.
var want = map[string]map[string]int{
	"06A906032HS": {"DS03": 7, "RC01": 26},
	"06A906032LP": {"DS01": 16, "DS03": 6, "MP02": 1, "XR01": 1, "RC01": 30},
	"4D1907558":   {"DS03": 1, "AX02": 3, "MP02": 39, "XR01": 5, "RC01": 6},
	"4Z7907551AA": {"XR01": 1, "MP01": 26, "MP02": 7, "RC01": 4},
	"4Z7907551R":  {"DS01": 24, "RC01": 44},
	"8D0907551F":  {"DS01": 20, "MP02": 450, "XR01": 2, "RC01": 45, "RC03": 108},
	"8D0907551G":  {"DS01": 23, "RC01": 18},
	"8D0907551H":  {"MP02": 7, "XR01": 3},
	"8D0907551K":  {"XR01": 2, "MP01": 64, "MP02": 8, "RC01": 2},
	"8D0907551M":  {"DS01": 1, "XR01": 3, "MP01": 13, "MP02": 16},
	"8D0907558E":  {"DS02": 216, "MP02": 3},
	"8D0907558M":  {"DS02": 68, "AX01": 10, "XR01": 10, "MP01": 333, "MP02": 49},
	"8N0906018CB": {"DS01": 13, "RC01": 25},
}

func load(t *testing.T, stem string) (*kp.File, []byte) {
	t.Helper()
	d := testenv.Archive(t)
	b, err := os.ReadFile(filepath.Join(d, stem+".kp"))
	if err != nil {
		testenv.Missing(t, "%v", err)
	}
	img := corpus.ArchiveImage(t, stem)
	f, err := kp.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return f, img
}

func TestLint(t *testing.T) {
	for stem, w := range want {
		t.Run(stem, func(t *testing.T) {
			t.Parallel()
			f, img := load(t, stem)
			r, err := Lint(f, img, Options{})
			if err != nil {
				t.Fatal(err)
			}
			wantFam := ME7
			if strings.HasPrefix(stem, "8D0907558") {
				wantFam = M3
			}
			if r.Family != wantFam {
				t.Errorf("family %s (%s), want %s", r.Family, r.FamilySource, wantFam)
			}
			got := map[string]int{}
			seen := map[string]bool{}
			for _, fd := range r.Findings {
				for _, m := range fd.Maps {
					k := m.ID
					if k == "" {
						k = `"` + m.Name + `"`
					}
					k = fd.Rule + " " + k + "/" + m.Axis
					if !seen[k] {
						seen[k] = true
						got[fd.Rule]++
					}
				}
			}
			if !reflect.DeepEqual(got, w) {
				t.Errorf("got %v, want %v", got, w)
			}
		})
	}
}

// TestApply fixes the findings of at least one confidence, re-encodes, and
// checks that the output parses to the fixed file and that those findings
// are gone.
func TestApply(t *testing.T) {
	for stem, conf := range map[string]string{"8D0907551G": High, "8D0907551M": High, "8D0907558E": High, "8D0907551F": Low} {
		t.Run(stem, func(t *testing.T) {
			t.Parallel()
			f, img := load(t, stem)
			r, err := Lint(f, img, Options{})
			if err != nil {
				t.Fatal(err)
			}
			sel := Select(r.Findings, nil, nil, conf)
			if len(sel) == 0 {
				t.Fatal("nothing to fix")
			}
			if err := Apply(f, sel); err != nil {
				t.Fatal(err)
			}
			out, err := f.Encode()
			if err != nil {
				t.Fatal(err)
			}
			g, err := kp.Parse(out)
			if err != nil {
				t.Fatal(err)
			}
			if jsonOf(t, f) != jsonOf(t, g) {
				t.Error("re-parsed output differs from the fixed file")
			}
			r2, err := Lint(g, img, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if left := Select(r2.Findings, nil, nil, conf); len(left) != 0 {
				t.Errorf("%d %s-confidence findings left, first %s", len(left), conf, left[0].ID)
			}
			if err := Apply(g, sel); err != nil && conf == High {
				t.Errorf("reapplying: %v", err)
			}
		})
	}
}

func TestIgnoreSharedAxis(t *testing.T) {
	var c fixtureCase
	for _, x := range fixtureCases(t) {
		if x.Name == "me7" {
			c = x
		}
	}
	f, img := c.build(t)
	var maps []*kp.Map
	for _, m := range f.Project.Maps {
		if m.ID == "SHARED_A" || m.ID == "SHARED_B" {
			maps = append(maps, m)
		}
	}
	if len(maps) != 2 {
		t.Fatalf("shared maps %d", len(maps))
	}
	maps[0].Nolint = []string{"DS01: first only"}
	r, err := Lint(f, img, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(r, "DS01@0x1010:4") {
		t.Fatal("one ignore dropped the shared finding")
	}
	maps[1].Nolint = []string{"DS01: second too"}
	r, err = Lint(f, img, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if hasFinding(r, "DS01@0x1010:4") {
		t.Fatal("both ignores kept the shared finding")
	}
}

// TestLateTableGate checks that an ignored confirmed table does not enable
// unused ones.
func TestLateTableGate(t *testing.T) {
	for _, c := range fixtureCases(t) {
		if c.Name != "late-tables" {
			continue
		}
		f, img := c.build(t)
		for _, m := range f.Project.Maps {
			if m.ID != "SAME_LEN" && m.ID != "UNUSED" {
				m.Nolint = []string{"RC03: test"}
			}
		}
		r, err := Lint(f, img, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(r, "RC03@0x1302:4") || hasFinding(r, "RC03@0x1402:10") {
			t.Errorf("findings %v", r.Findings)
		}
	}
}

func hasFinding(r Report, id string) bool {
	for _, fd := range r.Findings {
		if fd.ID == id {
			return true
		}
	}
	return false
}

func TestAxisRefKey(t *testing.T) {
	for _, c := range fixtureCases(t) {
		if c.Name != "me7" {
			continue
		}
		f, img := c.build(t)
		r, err := Lint(f, img, Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, fd := range r.Findings {
			for _, ref := range fd.Maps {
				if ref.Key == "" {
					t.Errorf("%s: empty key for %s", fd.ID, ref.ID)
				}
				if ref.Key != ref.ID {
					t.Errorf("%s: key %q, want id %q", fd.ID, ref.Key, ref.ID)
				}
			}
		}
	}
}

func TestCountDisagrees(t *testing.T) {
	n := 8
	bare := &kp.Axis{}
	for _, b := range []int{0, 32, 185, 255} {
		if countDisagrees(bare, &b, n) {
			t.Errorf("byte %d flagged as a count", b)
		}
	}
	bad := 9
	if !countDisagrees(bare, &bad, n) {
		t.Error("a plausible count that disagrees was kept")
	}
	if countDisagrees(bare, &n, n) {
		t.Error("a matching count was flagged")
	}
	declared := &kp.Axis{DataHeader: 1}
	odd := 255
	if !countDisagrees(declared, &odd, n) {
		t.Error("a declared header that disagrees was kept")
	}
}

func jsonOf(t *testing.T, f *kp.File) string {
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
