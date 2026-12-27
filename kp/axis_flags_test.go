package kp

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.nyet.org/xdfkit/internal/testenv"
)

func kpFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testenv.ModuleRoot(), "testdata", "kp", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestV2AxisFlagWord(t *testing.T) {
	b := kpFixture(t, "v2-fewmaps.kp")
	for _, tc := range []struct {
		name        string
		back, recip bool
		want        []byte
	}{
		{"backwards", true, false, []byte{1, 0, 0, 0}},
		{"reciprocal", false, true, []byte{0, 1, 0, 0}},
		{"both", true, true, []byte{1, 1, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := Parse(b)
			if err != nil {
				t.Fatal(err)
			}
			f.Project.Maps[0].X.Backwards = tc.back
			f.Project.Maps[0].X.Reciprocal = tc.recip
			out, err := f.Encode()
			if err != nil {
				t.Fatal(err)
			}
			g, err := Parse(out)
			if err != nil {
				t.Fatal(err)
			}
			got := g.Project.Maps[0].X
			if got.Backwards != tc.back || got.Reciprocal != tc.recip {
				t.Fatalf("back=%v recip=%v, want back=%v recip=%v", got.Backwards, got.Reciprocal, tc.back, tc.recip)
			}
			loc, err := g.Offset("project.maps[0].x.backwards")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(g.Project.intern[loc.Off:loc.Off+4], tc.want) {
				t.Fatalf("flag word %x, want %x", g.Project.intern[loc.Off:loc.Off+4], tc.want)
			}
			rloc, err := g.Offset("project.maps[0].x.reciprocal")
			if err != nil {
				t.Fatal(err)
			}
			if rloc.Off != loc.Off+1 {
				t.Fatalf("reciprocal off %d, want %d", rloc.Off, loc.Off+1)
			}
		})
	}
}

func TestV2AxisFlagWordRejects(t *testing.T) {
	b := kpFixture(t, "v2-fewmaps.kp")
	f, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	loc, err := f.Offset("project.maps[0].x.backwards")
	if err != nil {
		t.Fatal(err)
	}
	intern := append([]byte(nil), f.Project.intern...)
	intern[loc.Off] = 2
	z, err := zipIntern(intern)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := spliceZip(b, f, z)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(bad); err == nil {
		t.Fatal("parse should reject axis flag byte 2")
	}
}

func TestV1AxisReciprocalByte(t *testing.T) {
	b := kpFixture(t, "v1-fewmaps.kp")
	f, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	f.Project.Maps[0].X.Reciprocal = true
	out, err := f.Encode()
	if err != nil {
		t.Fatal(err)
	}
	g, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if !g.Project.Maps[0].X.Reciprocal {
		t.Fatal("v1 reciprocal did not round-trip")
	}
	loc, err := g.Offset("project.maps[0].x.reciprocal")
	if err != nil {
		t.Fatal(err)
	}
	if out[loc.Off] != 1 {
		t.Fatalf("v1 reciprocal byte %d", out[loc.Off])
	}
}
