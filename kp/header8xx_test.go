package kp

import (
	"os"
	"path/filepath"
	"testing"
)

func parseLocalKP(t *testing.T, parts ...string) *File {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"..", "testdata", "local"}, parts...)...))
	if err != nil {
		t.Skip(err)
	}
	f, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestHeader839Parse(t *testing.T) {
	f := parseLocalKP(t, "incoming", "csv", "06A906032HJ 0002.kp")
	if f.Layout() != OLS5 || f.HeaderID != 839 {
		t.Fatalf("layout %v header %d", f.Layout(), f.HeaderID)
	}
	if len(f.Project.Maps) != 4786 {
		t.Fatalf("maps %d", len(f.Project.Maps))
	}
	m := f.Project.Maps[0]
	if m.ID != "A0" || m.Start != 0x1609c || m.RWin != 2 || m.ViewMode != 1 || !m.Signed {
		t.Fatalf("map0 id=%q start=%x rwin=%d vm=%d signed=%v", m.ID, m.Start, m.RWin, m.ViewMode, m.Signed)
	}
	if len(f.Project.NameTrailer) != 105 || len(f.Project.VersionTrailer) != 109 {
		t.Fatalf("trailers %d %d", len(f.Project.NameTrailer), len(f.Project.VersionTrailer))
	}
	if m.ols5().PreX != 0 {
		t.Fatalf("839 PreX=%#x", m.ols5().PreX)
	}
	if _, err := f.Encode(); err == nil {
		t.Fatal("Encode of 8xx should fail")
	}
	if n := checkOLS5MapSpans(t, f.Project.Maps, true); n == 0 {
		t.Fatal("expected empty-ID maps in ME7 839 pack")
	}
}

func TestHeader839TemicParse(t *testing.T) {
	f := parseLocalKP(t, "incoming", "temic", "WinOLS (Audi A6 (Temic - DSG DL501 0B5 - Mappazk - ).kp")
	if f.Layout() != OLS5 || f.HeaderID != 839 {
		t.Fatalf("layout %v header %d", f.Layout(), f.HeaderID)
	}
	if len(f.Project.Maps) != 159 {
		t.Fatalf("maps %d", len(f.Project.Maps))
	}
	m0 := f.Project.Maps[0]
	if m0.ID != "" || m0.Name != "Limiter of Maximium Torque (Nm) #1" ||
		m0.Start != 0x201da || m0.End != 0x201dc || m0.Cols != 1 || m0.Rows != 1 ||
		m0.Value.Factor != 0.05 {
		t.Fatalf("map0 id=%q name=%q start=%#x end=%#x %dx%d factor=%g",
			m0.ID, m0.Name, m0.Start, m0.End, m0.Cols, m0.Rows, m0.Value.Factor)
	}
	checkOLS5MapSpans(t, f.Project.Maps, false)
	if _, err := f.Encode(); err == nil {
		t.Fatal("Encode of 8xx should fail")
	}
}

// checkOLS5MapSpans checks mapLayoutOK plus end-start == cols*rows*width when
// both dims are non-zero (holds on the 839 packs under test). If emptyIDOnly,
// only empty-ID maps are checked; the return is how many empty-ID maps were seen.
func checkOLS5MapSpans(t *testing.T, maps []*Map, emptyIDOnly bool) int {
	t.Helper()
	var empty int
	for i, m := range maps {
		if m.ID == "" {
			empty++
		} else if emptyIDOnly {
			continue
		}
		if err := m.mapLayoutOK(); err != "" {
			t.Fatalf("map[%d] %q id=%q: %s (start=%#x end=%#x %dx%d w=%d factor=%g)",
				i, m.Name, m.ID, err, m.Start, m.End, m.Cols, m.Rows, m.Width, m.Value.Factor)
		}
		if m.Cols > 0 && m.Rows > 0 {
			span := uint64(m.End - m.Start)
			want := uint64(m.Cols) * uint64(m.Rows) * uint64(m.Width)
			if m.End < m.Start || span != want {
				t.Fatalf("map[%d] %q span=%d want %d (start=%#x end=%#x)",
					i, m.Name, span, want, m.Start, m.End)
			}
		}
	}
	return empty
}

func TestHeader855Parse(t *testing.T) {
	f := parseLocalKP(t, "incoming", "csvgaps", "new good export all", "all maps KFKHFM in difference view.kp")
	if f.HeaderID != 855 || f.Layout() != OLS5 {
		t.Fatalf("layout %v header %d", f.Layout(), f.HeaderID)
	}
	if len(f.Project.Maps) != 4947 {
		t.Fatalf("maps %d", len(f.Project.Maps))
	}
	if f.Project.Maps[0].ols5().PreX != preXMagic {
		t.Fatalf("map0 PreX=%#x", f.Project.Maps[0].ols5().PreX)
	}
	var diff, pct int
	for _, m := range f.Project.Maps {
		if m.Difference {
			diff++
		}
		if m.Percent {
			pct++
		}
	}
	if diff != 2 || pct != 1 {
		t.Fatalf("difference=%d percent=%d", diff, pct)
	}
	if _, err := f.Encode(); err == nil {
		t.Fatal("Encode of 8xx should fail")
	}
}

func TestHeader859Parse(t *testing.T) {
	f := parseLocalKP(t, "incoming", "Test.kp")
	if f.HeaderID != 859 || f.Layout() != OLS5 {
		t.Fatalf("layout %v header %d", f.Layout(), f.HeaderID)
	}
	// Intern count is 74732; parse stops at the OLS5 post-maps stub.
	if n := len(f.Project.Maps); n < 73000 || n > 74732 {
		t.Fatalf("maps %d", n)
	}
	m0 := f.Project.Maps[0]
	if m0.ID != "BMWlpa_rat_EfpPwmEngStrt_M" || m0.Marked != 0 {
		t.Fatalf("map0 id=%q marked=%d", m0.ID, m0.Marked)
	}
	ex := m0.ols5()
	if len(ex.CommentPre) != 16 {
		t.Fatalf("CommentPre %d", len(ex.CommentPre))
	}
	var big int
	for _, m := range f.Project.Maps {
		if len(m.ols5().MarkedExtra) > 1024 {
			big++
		}
	}
	if big < 100 {
		t.Fatalf("expected many large MarkedExtra enum tables, got %d", big)
	}
	if _, err := f.Encode(); err == nil {
		t.Fatal("Encode of 8xx should fail")
	}
}

func TestHeader855OriginalIgnore(t *testing.T) {
	kfkhfm := func(name string) *Map {
		f := parseLocalKP(t, "incoming", "csvgaps", "new good export all", name)
		for _, m := range f.Project.Maps {
			if m.ID == "KFKHFM" {
				return m
			}
		}
		t.Fatal("KFKHFM missing")
		return nil
	}
	n, ig := kfkhfm("all maps KFKHFM in normal view.kp"), kfkhfm("all maps KFKHFM in ignore factor offset view.kp")
	if n.Original != 0 || ig.Original != 1 || n.Difference || ig.Difference || n.Percent || ig.Percent {
		t.Fatalf("Original normal=%d ignore=%d diff/pct=%v/%v %v/%v",
			n.Original, ig.Original, n.Difference, ig.Difference, n.Percent, ig.Percent)
	}
}
