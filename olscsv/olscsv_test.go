package olscsv

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadWriteSample(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "testdata", "olscsv", "sample.csv"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Read(b, "sample.csv")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Objects) != 2 {
		t.Fatalf("objects %d", len(m.Objects))
	}
	o0 := m.Objects[0]
	if o0.ID != "TSTA" || o0.Address != 0x1000 || o0.CPU == nil || *o0.CPU != 0x801000 || o0.VisLevel != 1 {
		t.Fatalf("obj0 %+v", o0)
	}
	o1 := m.Objects[1]
	if o1.ID != "TSTB" || o1.Cols != 4 || o1.Data.Bits != 16 || o1.CPU == nil || *o1.CPU != 0x802000 || o1.X == nil || o1.X.Source != "image" || o1.X.CPU == nil || *o1.X.CPU != 0x803000 {
		t.Fatalf("obj1 %+v x=%+v", o1, o1.X)
	}
	out, err := Write(m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), Magic) {
		t.Fatalf("header %q", string(out[:min(40, len(out))]))
	}
	m2, err := Read(out, "round.csv")
	if err != nil {
		t.Fatal(err)
	}
	if len(m2.Objects) != 2 || m2.Objects[0].ID != "TSTA" || m2.Objects[0].CPU == nil || *m2.Objects[0].CPU != 0x801000 || m2.Objects[1].Address != 0x2000 {
		t.Fatalf("roundtrip %+v", m2.Objects)
	}
}

func TestDetectMagic(t *testing.T) {
	if !strings.HasPrefix(Magic, "Name;IdName;FolderName") {
		t.Fatal(Magic)
	}
}

func TestCSVEncoding(t *testing.T) {
	latin1 := []byte("Name;IdName;FolderName;Type;Columns;Rows;Fieldvalues.StartAddr\nSekund\xe4r;SEC;F;eEinzel;1;1;$1000\n")
	m, err := Read(latin1, "latin1.csv")
	if err != nil {
		t.Fatal(err)
	}
	if m.Objects[0].Description != "Sekund\u00e4r" {
		t.Fatalf("latin1 %q", m.Objects[0].Description)
	}
	m.Objects[0].Description = "Luftf\u00fcllung"
	m.Objects[0].Comment = "\u00b0C"
	out, err := Write(m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "Luftf\u00fcllung") || strings.Contains(string(out), string([]byte{0xfc})) {
		t.Fatalf("utf-8 write %q", out)
	}
	got, err := Read(out, "utf8.csv")
	if err != nil {
		t.Fatal(err)
	}
	if got.Objects[0].Description != "Luftf\u00fcllung" || got.Objects[0].Comment != "\u00b0C" {
		t.Fatalf("roundtrip %+v", got.Objects[0])
	}
}

func TestFmtFloatNegativeZero(t *testing.T) {
	if got := fmtFloat(0); got != "0" {
		t.Errorf("fmtFloat(0) = %q", got)
	}
	neg := math.Copysign(0, -1)
	if got := fmtFloat(neg); got != "0" {
		t.Errorf("fmtFloat(-0) = %q", got)
	}
}
