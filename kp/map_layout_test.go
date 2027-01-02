package kp

import (
	"math"
	"testing"
)

func TestMapLayoutOK(t *testing.T) {
	base := Map{Width: 2, Cols: 1, Rows: 1, Precision: 2, Start: 0x100, End: 0x102, Value: Value{Factor: 0.05}}
	cases := []struct {
		name    string
		mut     func(*Map)
		wantErr bool
	}{
		{"ok", nil, false},
		{"wide", func(m *Map) { m.Cols = 513 }, false},
		{"stub", func(m *Map) { m.Width, m.Cols, m.Precision, m.End, m.Value.Factor = 1, 0, 0, m.Start, 1 }, false},
		{"width", func(m *Map) { m.Width = 0 }, true},
		{"cols", func(m *Map) { m.Cols = maxMapDim + 1 }, true},
		{"precision", func(m *Map) { m.Precision = -256 }, true},
		{"stub-span", func(m *Map) { m.Cols, m.End = 0, m.Start+1 }, true},
		{"factor", func(m *Map) { m.Value.Factor = math.Inf(1) }, true},
		{"aimv", func(m *Map) { m.Value.Factor = 691199646105.7812 }, false},
		{"factor-cap", func(m *Map) { m.Value.Factor = maxMapFactor * 2 }, true},
	}
	for _, tc := range cases {
		m := base
		if tc.mut != nil {
			tc.mut(&m)
		}
		err := m.mapLayoutOK()
		if (err != "") != tc.wantErr {
			t.Fatalf("%s: err=%q wantErr=%v", tc.name, err, tc.wantErr)
		}
	}
}

func TestCheckMapsImageSize(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("want fail on disagreeing ImageSize")
		}
	}()
	checkMapsImageSize(&codec{b: []byte{0}}, []*Map{
		{ImageSize: 0x180000},
		{ImageSize: 0x18000000},
	})
}
