package a2l

import (
	"slices"
	"strings"
	"testing"

	"go.nyet.org/xdfkit/model"
)

const sample = `
ASAP2_VERSION 1 31
/begin PROJECT DEMO ""
  /begin HEADER ""
    VERSION "1.2"
  /end HEADER
  /begin MODULE MOD ""
    /begin MOD_COMMON ""
      BYTE_ORDER MSB_LAST
      ALIGNMENT_BYTE 1
      ALIGNMENT_WORD 2
      ALIGNMENT_LONG 2
    /end MOD_COMMON
    /begin MEMORY_SEGMENT SEG ""
      DATA FLASH INTERN
      0x810000
      0x1000
      -1 -1 -1 -1 -1
    /end MEMORY_SEGMENT
    /begin COMPU_METHOD ident ""
      RAT_FUNC "%3.0" ""
      COEFFS 0 1 0 0 0 1
    /end COMPU_METHOD
    /begin COMPU_METHOD recip ""
      RAT_FUNC "%6.1" "1/s"
      COEFFS 0 0 2560 0 1 0
    /end COMPU_METHOD
    /begin COMPU_METHOD odd ""
      RAT_FUNC "%3.0" ""
      COEFFS 1 0 0 0 0 1
    /end COMPU_METHOD
    /begin RECORD_LAYOUT Kf
      NO_AXIS_PTS_X 1 UBYTE
      AXIS_PTS_X 2 UBYTE
      FNC_VALUES 3 UWORD COLUMN_DIR DIRECT
    /end RECORD_LAYOUT
    /begin RECORD_LAYOUT Scalar
      FNC_VALUES 1 UBYTE
    /end RECORD_LAYOUT
    /begin RECORD_LAYOUT AxisLay
      NO_AXIS_PTS_X 1 UBYTE
      AXIS_PTS_X 2 UWORD INDEX_INCR DIRECT
    /end RECORD_LAYOUT
    /begin AXIS_PTS SST "speed"
      0x800100
      NO_INPUT
      AxisLay
      0
      ident
      4
      0
      100
    /end AXIS_PTS
    /begin CHARACTERISTIC Curve "a curve"
      CURVE
      0x800200
      Kf
      0
      recip
      0
      10
      /begin AXIS_DESCR STD_AXIS
        NO_INPUT
        ident
        4
        0
        10
      /end AXIS_DESCR
    /end CHARACTERISTIC
    /begin CHARACTERISTIC Map "a map"
      MAP
      0x800300
      Scalar
      0
      ident
      0
      1
      /begin AXIS_DESCR COM_AXIS
        NO_INPUT
        ident
        4
        0
        100
        AXIS_PTS_REF SST
      /end AXIS_DESCR
      /begin AXIS_DESCR FIX_AXIS
        NO_INPUT
        ident
        3
        0
        2
        FIX_AXIS_PAR 0 0 3
      /end AXIS_DESCR
    /end CHARACTERISTIC
    /begin CHARACTERISTIC Block "bytes"
      VAL_BLK
      0x810020
      Scalar
      0
      ident
      0
      1
      NUMBER 8
    /end CHARACTERISTIC
    /begin CHARACTERISTIC Odd "odd scale"
      VALUE
      0x800500
      Scalar
      0
      odd
      0
      1
    /end CHARACTERISTIC
    /begin CHARACTERISTIC Cube "no"
      CUBOID
      0x800400
      Scalar
      0
      ident
      0
      1
    /end CHARACTERISTIC
    /begin MEASUREMENT M ""
      UBYTE ident 1 0 0 255
      ECU_ADDRESS 0x800000
    /end MEASUREMENT
    /begin FUNCTION F1 "group"
      /begin DEF_CHARACTERISTIC
        Curve
      /end DEF_CHARACTERISTIC
    /end FUNCTION
  /end MODULE
/end PROJECT
`

func TestRead(t *testing.T) {
	m, warnings, err := Read([]byte(sample), "demo.a2l")
	if err != nil {
		t.Fatal(err)
	}
	if m.Provenance.Format != "a2l" || m.Provenance.Origin != "a2l" || m.Provenance.File != "demo.a2l" {
		t.Fatalf("provenance %+v", m.Provenance)
	}
	if m.Project.Name != "DEMO" || m.Project.Version != "1.2" {
		t.Fatalf("project %+v", m.Project)
	}
	byID := map[string]*model.Object{}
	for _, o := range m.Objects {
		byID[o.ID] = o
	}
	c := byID["Curve"]
	if c == nil || c.Shape != "1d" || c.Cols != 4 || c.Address != 0x206 || c.CPU == nil || *c.CPU != 0x800206 {
		t.Fatalf("curve %+v", c)
	}
	if c.Data.Bits != 16 || c.Data.Endian != "little" || !c.Value.Conversion.Reciprocal || c.Value.Conversion.Factor != 2560 || c.Value.Precision != 1 || c.Value.Units != "1/s" {
		t.Fatalf("curve value %+v data %+v", c.Value, c.Data)
	}
	if c.X == nil || c.X.Source != "image" || c.X.Address == nil || *c.X.Address != 0x201 || c.X.CPU == nil || *c.X.CPU != 0x800201 || c.X.Data.Bits != 8 {
		t.Fatalf("curve axis %+v", c.X)
	}
	if len(c.Categories) != 1 || m.Categories[c.Categories[0]].Name != "F1" {
		t.Fatalf("categories %+v obj %v", m.Categories, c.Categories)
	}
	mp := byID["Map"]
	if mp == nil || mp.Shape != "2d" || mp.Rows != 3 || mp.Cols != 4 || mp.Address != 0x300 {
		t.Fatalf("map %+v", mp)
	}
	if mp.X == nil || mp.X.Address == nil || *mp.X.Address != 0x102 || mp.Y == nil || mp.Y.Source != "ordinal" {
		t.Fatalf("map axes x %+v y %+v", mp.X, mp.Y)
	}
	sst := byID["SST"]
	if sst == nil || sst.Shape != "1d" || sst.Address != 0x102 || sst.CPU == nil || *sst.CPU != 0x800102 || sst.Cols != 4 || sst.Data.Bits != 16 || sst.X == nil || sst.X.Source != "ordinal" {
		t.Fatalf("axis pts %+v", sst)
	}
	blk := byID["Block"]
	if blk == nil || blk.Shape != "1d" || blk.Cols != 8 || blk.Address != 0x10020 || blk.CPU == nil || *blk.CPU != 0x810020 || blk.X == nil || blk.X.Source != "ordinal" {
		t.Fatalf("valblk %+v", blk)
	}
	if _, ok := byID["Cube"]; ok {
		t.Fatal("cuboid was kept")
	}
	odd := false
	meas := false
	for _, w := range warnings {
		if strings.Contains(w, "not linear") {
			odd = true
		}
		if strings.Contains(w, "MEASUREMENT") {
			meas = true
		}
	}
	if !odd || !meas {
		t.Fatalf("warnings %v", warnings)
	}
}

func TestDamosLayout(t *testing.T) {
	const src = `
/begin PROJECT P ""
/begin MODULE M ""
/begin MOD_COMMON ""
  BYTE_ORDER MSB_LAST
  S_REC_LAYOUT DAMOS
/end MOD_COMMON
/begin COMPU_METHOD ident ""
  RAT_FUNC "%3.0" ""
  COEFFS 0 1 0 0 0 1
/end COMPU_METHOD
/begin COMPU_METHOD zk ""
  RAT_FUNC "%6.1" "ms"
  COEFFS 0 0 10240 0 1 40
/end COMPU_METHOD
/begin RECORD_LAYOUT Curve
  NO_AXIS_PTS_X 1 UBYTE
  AXIS_PTS_X 2 UBYTE INDEX_INCR DIRECT
  FNC_VALUES 3 UWORD COLUMN_DIR DIRECT
/end RECORD_LAYOUT
/begin RECORD_LAYOUT Map
  NO_AXIS_PTS_X 1 UBYTE
  NO_AXIS_PTS_Y 2 UBYTE
  AXIS_PTS_X 3 UBYTE INDEX_INCR DIRECT
  AXIS_PTS_Y 4 UBYTE INDEX_INCR DIRECT
  FNC_VALUES 5 UBYTE COLUMN_DIR DIRECT
/end RECORD_LAYOUT
/begin CHARACTERISTIC Curve "say ""hi"""
  CURVE 0x800010 Curve 0 ident 0 1
  /begin AXIS_DESCR STD_AXIS x ident 4 0 1 /end AXIS_DESCR
/end CHARACTERISTIC
/begin CHARACTERISTIC Map "m"
  MAP 0x800100 Map 0 ident 0 1
  /begin AXIS_DESCR STD_AXIS row ident 6 0 1 /end AXIS_DESCR
  /begin AXIS_DESCR STD_AXIS col ident 4 0 1 /end AXIS_DESCR
/end CHARACTERISTIC
/begin CHARACTERISTIC Time "t"
  VALUE 0x800200 Kw 0 zk 0 1
/end CHARACTERISTIC
/begin CHARACTERISTIC ID "BOSCH"
  ASCII 0x800300 Kwb 0 KennText 0 1
  NUMBER 12
/end CHARACTERISTIC
/end MODULE
/end PROJECT
`
	m, _, err := Read([]byte(src), "d.a2l")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]*model.Object{}
	for _, o := range m.Objects {
		by[o.ID] = o
	}
	c := by["Curve"]
	if c == nil || c.Description != `say "hi"` || c.Address != 0x16 || c.Cols != 4 || c.X == nil || c.X.Address == nil || *c.X.Address != 0x11 {
		t.Fatalf("curve %+v", c)
	}
	mp := by["Map"]
	if mp == nil || mp.Rows != 6 || mp.Cols != 4 || mp.Y == nil || mp.X == nil || mp.Y.Address == nil || *mp.Y.Address != 0x102 {
		t.Fatalf("map %+v x %+v y %+v", mp, mp.X, mp.Y)
	}
	tm := by["Time"]
	if tm == nil || !tm.Value.Conversion.Reciprocal || tm.Value.Conversion.Factor != 10240 || tm.Value.Conversion.Offset != -40 {
		t.Fatalf("time %+v", tm.Value.Conversion)
	}
	id := by["ID"]
	if id == nil || id.Shape != "1d" || id.Cols != 12 || id.Address != 0x300 {
		t.Fatalf("ascii %+v", id)
	}
}

func TestNotA2L(t *testing.T) {
	if _, _, err := Read([]byte("not a file\n"), "x"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestReadMissingVersion(t *testing.T) {
	b := []byte(strings.Replace(sample, "ASAP2_VERSION 1 31\n", "", 1))
	m, warnings, err := Read(b, "demo.a2l")
	if err != nil {
		t.Fatal(err)
	}
	if m.Project.Name != "DEMO" || len(m.Objects) == 0 {
		t.Fatalf("project %+v objects %d", m.Project, len(m.Objects))
	}
	if !slices.Contains(warnings, "ASAP2_VERSION missing") {
		t.Fatalf("warnings %v", warnings)
	}
}
