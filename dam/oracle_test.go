package dam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.nyet.org/xdfkit/internal/testenv"
	"go.nyet.org/xdfkit/model"
	"go.nyet.org/xdfkit/xdf"
)

// The .dam files are committed under testdata/damos. Corpus defs JSON is
// not the oracle: a handmade definition can differ from the DAMOS source.
// When the archive has a KP, that compare is reported. The same model is
// written to KP and XDF and read back.
func TestOracle(t *testing.T) {
	root := testenv.ModuleRoot()
	cases := []struct {
		file, kp string
	}{
		{"06A906032S-0004.dam", ""},
		{"06A906032HF-0006.dam", ""},
		{"8D0907551M-0002.dam", "8D0907551M.kp"},
	}
	for _, c := range cases {
		b, err := os.ReadFile(filepath.Join(root, "testdata", "damos", c.file))
		if err != nil || len(b) == 0 {
			testenv.Missing(t, "testdata/damos/%s", c.file)
		}
		got, _, err := Read(b, c.file)
		if err != nil {
			t.Errorf("%s: %v", c.file, err)
			continue
		}
		if c.kp != "" {
			kb, err := os.ReadFile(filepath.Join(root, "testdata/archive/ecuxplot", c.kp))
			if err != nil {
				t.Errorf("%s: %v", c.kp, err)
			} else if kp, err := model.ReadKP(kb, c.kp); err != nil {
				t.Errorf("%s: %v", c.kp, err)
			} else {
				report(t, c.kp, got, kp, false)
			}
		}
		roundTrip(t, c.file, got)
	}
}

func roundTrip(t *testing.T, name string, want *model.Model) {
	t.Helper()
	f, err := want.KP(nil)
	if err != nil {
		t.Errorf("%s kp: %v", name, err)
		return
	}
	kb, err := f.Encode()
	if err != nil {
		t.Errorf("%s kp encode: %v", name, err)
		return
	}
	back, err := model.ReadKP(kb, name)
	if err != nil {
		t.Errorf("%s kp read: %v", name, err)
	} else {
		report(t, name+" kp", back, want, true)
	}
	xb, err := xdf.Write(want, nil, name)
	if err != nil {
		t.Errorf("%s xdf: %v", name, err)
		return
	}
	meta, err := xdf.Meta(want, xb, "xdfkit test")
	if err != nil {
		t.Errorf("%s meta: %v", name, err)
		return
	}
	back, _, err = xdf.Read(xb, meta)
	if err != nil {
		t.Errorf("%s xdf read: %v", name, err)
		return
	}
	report(t, name+" xdf", back, want, true)
}

func report(t *testing.T, label string, got, ref *model.Model, strict bool) {
	t.Helper()
	at := map[string]*model.Object{}
	for _, o := range got.Objects {
		if at[o.ID] == nil {
			at[o.ID] = o
		}
	}
	var addr, axis, shape, missing, n int
	var sample []string
	for _, o := range ref.Objects {
		g := at[o.ID]
		if g == nil {
			missing++
			continue
		}
		n++
		if g.Address != o.Address {
			addr++
			if len(sample) < 8 {
				sample = append(sample, o.ID+" address")
			}
		}
		if o.X != nil && o.X.Address != nil && (g.X == nil || g.X.Address == nil || *g.X.Address != *o.X.Address) {
			axis++
		}
		if o.Y != nil && o.Y.Address != nil && (g.Y == nil || g.Y.Address == nil || *g.Y.Address != *o.Y.Address) {
			axis++
		}
		if g.Shape != o.Shape || g.Rows != o.Rows || g.Cols != o.Cols {
			shape++
			if len(sample) < 8 {
				sample = append(sample, o.ID+" shape")
			}
		}
	}
	t.Logf("%s: %d names, missing %d, address %d, axis %d, shape %d",
		label, n, missing, addr, axis, shape)
	if !strict {
		return
	}
	if missing > 0 || addr > 0 || axis > 0 || shape > 0 {
		t.Errorf("%s: missing %d, address %d, axis %d, shape %d (%s)", label, missing, addr, axis, shape, strings.Join(sample, ", "))
	}
}
