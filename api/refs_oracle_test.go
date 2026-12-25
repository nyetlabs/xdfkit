package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.nyet.org/xdfkit/internal/corpus"
	"go.nyet.org/xdfkit/model"
)

// TestRefsOracle converts each stored A2L or DAMOS ref and checks object ids
// and addresses against the matching origin a2l or damos definition. KP refs
// stay out: the KP reader already has the mapdump archive oracle.
func TestRefsOracle(t *testing.T) {
	c := corpus.Open(t)
	var refs []string
	for _, ext := range []string{"*.a2l", "*.dam"} {
		m, err := filepath.Glob(filepath.Join(c.Dir, "refs", ext))
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, m...)
	}
	if len(refs) == 0 {
		t.Fatal("no A2L or DAMOS refs")
	}
	for _, path := range refs {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := loadModel(b, name, nil)
			if err != nil {
				t.Fatal(err)
			}
			stem := strings.TrimSuffix(name, filepath.Ext(name))
			db, err := os.ReadFile(filepath.Join(c.Dir, "defs", stem+".json"))
			if err != nil {
				t.Fatal(err)
			}
			ref := new(model.Model)
			if err := json.Unmarshal(db, ref); err != nil {
				t.Fatal(err)
			}
			if ref.Provenance == nil || (ref.Provenance.Origin != "a2l" && ref.Provenance.Origin != "damos") {
				t.Fatalf("origin %v", ref.Provenance)
			}
			if got.Provenance == nil || got.Provenance.SHA256 != ref.Provenance.SHA256 {
				t.Fatalf("sha256 convert %v, def %s", got.Provenance, ref.Provenance.SHA256)
			}
			at := map[string]model.Addr{}
			for _, o := range got.Objects {
				at[o.ID] = o.Address
			}
			seen := map[string]bool{}
			for _, o := range ref.Objects {
				seen[o.ID] = true
				a, ok := at[o.ID]
				if !ok {
					t.Errorf("missing %s", o.ID)
				} else if a != o.Address {
					t.Errorf("%s address 0x%X, def 0x%X", o.ID, uint32(a), uint32(o.Address))
				}
			}
			for id := range at {
				if !seen[id] {
					t.Errorf("extra %s", id)
				}
			}
		})
	}
}
