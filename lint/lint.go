// Package lint checks a KP file's image axes and maps against the flash
// image, and its map end addresses, and proposes fixes (docs/autocorrect.md).
// Findings are grouped by address, so an axis shared by several maps is
// reported once.
// Apply makes the proposed changes to a kp.File; only fixed-width fields that
// are already decoded change.
package lint

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.nyet.org/xdfkit/kp"
)

// Families: how an ECU stores axis points.
const (
	ME7 = "me7" // absolute values, preceded by a count byte (ME7.x)
	M3  = "m3"  // "EEPROM, subtract" offsets, preceded by [variable id][count] (Motronic M3.x, M5.x)
)

// Confidence levels, highest first.
const (
	High   = "high"
	Medium = "medium"
	Low    = "low"
	None   = "n/a" // report only
)

var confRank = map[string]int{High: 3, Medium: 2, Low: 1, None: 0}

// AtLeast reports whether confidence c meets the minimum min.
func AtLeast(c, min string) bool { return confRank[c] >= confRank[min] }

// AxisRef names one map axis that uses a finding's axis.
type AxisRef struct {
	Index int    `json:"index"`
	Key   string `json:"key,omitempty"` // model object key when the map came from model JSON
	ID    string `json:"id"`
	Name  string `json:"name"`
	Axis  string `json:"axis,omitempty"` // x or y; empty for map findings
}

// Fix is a proposed change; nil fields are left alone.
type Fix struct {
	DataSource *kp.DataSource `json:"dataSource,omitempty"`
	Signed     *bool          `json:"signed,omitempty"`
	End        *uint32        `json:"end,omitempty"`
	Points     *int           `json:"points,omitempty"`  // new axis point count (AX01) or map cols (RC03); map cols/rows and end follow
	Addr       *uint32        `json:"addr,omitempty"`    // new axis address (AX02, RC01)
	Start      *uint32        `json:"start,omitempty"`   // new map start (RC01 to RC03); end follows
	DataOrg    *kp.DataOrg    `json:"dataOrg,omitempty"` // new axis DataOrg (RC01 axis-width)
}

// Finding is one problem with one axis (address and point count) or one map
// (start address and byte length, rules MP01 to RC03 and MP02), with the evidence and the
// proposed fix.
type Finding struct {
	ID         string         `json:"id"` // RULE@0xADDR:POINTS
	Rule       string         `json:"rule"`
	Confidence string         `json:"confidence"`
	Message    string         `json:"message"`
	Addr       uint32         `json:"addr"`
	Points     int            `json:"points"` // bytes for map findings
	DataSource *kp.DataSource `json:"dataSource,omitempty"`
	DataOrg    kp.DataOrg     `json:"dataOrg"`
	Signed     bool           `json:"signed"`
	Values     []int64        `json:"values,omitempty"`     // raw, as stored
	Subtracted []int64        `json:"subtracted,omitempty"` // Values as WinOLS shows a "subtract" axis
	Opposite   []int64        `json:"opposite,omitempty"`   // raw, with the other signedness
	Later      []int64        `json:"later,omitempty"`      // RC01: raw, read one byte later
	Earlier    []int64        `json:"earlier,omitempty"`    // RC01, RC03: raw, read one byte earlier
	Narrow     []int64        `json:"narrow,omitempty"`     // RC01: axis read as 8-bit one byte earlier
	CountByte  *int           `json:"countByte,omitempty"`  // before an 8-bit axis, Narrow, or RC03 Earlier
	Record     *Record        `json:"record,omitempty"`     // RC01 to RC03: the record the image holds there
	Cause      string         `json:"cause,omitempty"`      // RC01 to RC03: how the def differs from Record
	End        *uint32        `json:"end,omitempty"`        // stored map end address
	Fix        *Fix           `json:"fix,omitempty"`
	Maps       []AxisRef      `json:"maps"`
}

// Options select the family; empty means detect it from the image.
type Options struct {
	Family string `json:"family,omitempty"`
}

// Report is the result of a lint run.
type Report struct {
	Family       string    `json:"family"`
	FamilySource string    `json:"familySource"` // "ident ME7.1", or "option"
	Findings     []Finding `json:"findings"`
}

// identRe matches Bosch identification strings such as
// 40/1/ME7.1/5/6005.01//22m/DstC2o/011200/ and 5655/1/M3.82/03/400600/DAMOS3N2/....
var identRe = regexp.MustCompile(`[0-9]{1,4}/[0-9]/(M[A-Z0-9.]+)/[0-9]{1,3}/[!-~]*/`)

// Family names the axis storage family of an image from its Bosch
// identification string, and the evidence.
func Family(img []byte) (string, string, error) {
	m := identRe.FindSubmatch(img)
	if m == nil {
		return "", "", fmt.Errorf("no Bosch identification string in the image; give the family (%s or %s)", ME7, M3)
	}
	id := string(m[1])
	switch {
	case strings.HasPrefix(id, "ME7"):
		return ME7, "ident " + id, nil
	case strings.HasPrefix(id, "M3.") || strings.HasPrefix(id, "M5."):
		return M3, "ident " + id, nil
	}
	return "", "", fmt.Errorf("unknown ECU family %s; give the family (%s or %s)", id, ME7, M3)
}

// Known reports whether rule is a lint rule id.
func Known(rule string) bool { return kp.KnownLintRule(rule) }
func ignores(m *kp.Map, rule string) bool {
	for _, e := range m.Nolint {
		id, _, _ := strings.Cut(e, ":")
		if strings.TrimSpace(id) == rule {
			return true
		}
	}
	return false
}

// Lint checks every defined image axis of every map.
func Lint(f *kp.File, img []byte, opt Options) (Report, error) {
	r := Report{Family: opt.Family, FamilySource: "option"}
	if r.Family == "" {
		var err error
		if r.Family, r.FamilySource, err = Family(img); err != nil {
			return r, err
		}
	} else if r.Family != ME7 && r.Family != M3 {
		return r, fmt.Errorf("unknown family %q (want %s or %s)", r.Family, ME7, M3)
	}
	spans := mapSpans(f.Project.Maps)
	byID := map[string]int{}
	add := func(fd *Finding, m *kp.Map, axis string) {
		if fd == nil {
			return
		}
		ref := AxisRef{Index: m.Index, Key: m.Key, ID: m.ID, Name: m.Name, Axis: axis}
		if i, ok := byID[fd.ID]; ok {
			r.Findings[i].Maps = append(r.Findings[i].Maps, ref)
			return
		}
		fd.Maps = []AxisRef{ref}
		byID[fd.ID] = len(r.Findings)
		r.Findings = append(r.Findings, *fd)
	}
	for _, m := range f.Project.Maps {
		add(checkEnd(m), m, "")
		add(checkAlign(m, img, r.Family), m, "")
		add(checkHeader(m, img, r.Family, spans), m, "")
		add(check(m.X, int(m.Cols), m.Y, int(m.Rows), img, r.Family), m, "x")
		add(check(m.Y, int(m.Rows), m.X, int(m.Cols), img, r.Family), m, "y")
	}
	if r.Family == ME7 {
		checkLateTables(f.Project.Maps, img, add)
	}
	r.Findings = append(r.Findings, checkOverlap(f.Project.Maps)...)
	byIndex := map[int]*kp.Map{}
	for _, m := range f.Project.Maps {
		byIndex[m.Index] = m
	}
	kept := r.Findings[:0]
	for _, fd := range r.Findings {
		drop := len(fd.Maps) > 0
		for _, ref := range fd.Maps {
			if m := byIndex[ref.Index]; m == nil || !ignores(m, fd.Rule) {
				drop = false
				break
			}
		}
		if !drop {
			kept = append(kept, fd)
		}
	}
	r.Findings = kept
	sort.Slice(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		return a.Addr < b.Addr || a.Addr == b.Addr && a.ID < b.ID
	})
	return r, nil
}

// check applies the rules to one axis of n points and returns its finding, if
// any; other is the map's other axis, of on points.
func check(a *kp.Axis, n int, other *kp.Axis, on int, img []byte, family string) *Finding {
	if !imageAxis(a, n) {
		return nil
	}
	w := a.DataOrg.Width()
	v := read(img, a.Addr, n, a.DataOrg, a.Signed)
	if v == nil {
		return nil
	}
	fd := &Finding{
		Points: n, Addr: a.Addr, DataSource: &a.DataSource, DataOrg: a.DataOrg, Signed: a.Signed,
		Values: v, Subtracted: subtracted(v, w),
	}
	if w == 1 && a.Addr >= 1 {
		c := int(img[a.Addr-1])
		fd.CountByte = &c
	}
	opp := read(img, a.Addr, n, a.DataOrg, !a.Signed)
	delta := a.DataSource != kp.DSEeprom
	set := func(rule, conf, msg string, fix *Fix) *Finding {
		fd.ID = fmt.Sprintf("%s@0x%x:%d", rule, a.Addr, n)
		fd.Rule, fd.Confidence, fd.Message, fd.Fix = rule, conf, msg, fix
		return fd
	}
	if family == ME7 && w > 1 && a.Addr%2 == 1 {
		fd.Later = read(img, a.Addr+1, n, a.DataOrg, a.Signed)
		fd.Earlier = read(img, a.Addr-1, n, a.DataOrg, a.Signed)
		fd.Narrow = read(img, a.Addr-1, n, kp.DataOrg(1), a.Signed)
		fd.CountByte = nil
		if a.Addr >= 2 {
			c := int(img[a.Addr-2])
			fd.CountByte = &c
		}
		var mono []string
		for _, r := range []struct {
			v    []int64
			what string
		}{{v, "as stored"}, {fd.Later, "one byte later"}, {fd.Earlier, "one byte earlier"}, {fd.Narrow, "as 8-bit one byte earlier"}} {
			if monotonic(r.v) {
				mono = append(mono, r.what)
			}
		}
		if len(mono) == 0 {
			mono = []string{"no reading"}
		}
		if w == 2 {
			fd.Cause, fd.Record = axisRecord(a, n, other, on, img)
		}
		fix, conf := recordFix(fd.Cause, fd.Record), None
		if fix != nil {
			conf = Low
		}
		return set("RC01", conf, fmt.Sprintf("%d-bit axis at an odd address (ME7 stores 16-bit data at even addresses); monotonic: %s; %s", 8*w, strings.Join(mono, ", "), describe(fd.Cause, fd.Record)), fix)
	}
	if allEqual(v) {
		return set("XR01", None, "all values identical: wrong address or size", nil)
	}
	if family == ME7 {
		switch {
		case delta && monotonic(v):
			return set("DS01", High, fmt.Sprintf("%s axis, but ME7 axes are absolute and the plain values are monotonic", a.DataSource), &Fix{DataSource: ptr(kp.DSEeprom)})
		case delta && monotonic(opp):
			fd.Opposite = opp
			return set("DS01", Medium, fmt.Sprintf("%s axis, but ME7 axes are absolute; monotonic only with the opposite signedness", a.DataSource), &Fix{DataSource: ptr(kp.DSEeprom), Signed: ptr(!a.Signed)})
		case delta:
			return set("XR01", None, fmt.Sprintf("%s axis that is not monotonic plain either: check address, size or type", a.DataSource), nil)
		case !monotonic(v) && monotonic(opp):
			fd.Opposite = opp
			return set("DS03", Medium, "monotonic only with the opposite signedness", &Fix{Signed: ptr(!a.Signed)})
		case !monotonic(v):
			if fd := r5(a, n, img, set); fd != nil {
				return fd
			}
			return set("XR01", None, "not monotonic: check address, size or type", nil)
		}
		return nil
	}
	sub := increasing(fd.Subtracted) && fd.Subtracted[0] >= 0
	switch {
	case !delta && !monotonic(v) && sub:
		return set("DS02", High, "plain axis in an M3.x image that is increasing only read as \"EEPROM, subtract\"", &Fix{DataSource: ptr(kp.DSEepromSubtract)})
	case a.DataSource == kp.DSEepromSubtract && sub:
		return nil
	case countDisagrees(a, fd.CountByte, n):
		c := *fd.CountByte
		msg := fmt.Sprintf("count byte before the axis is %d, axis size is %d: check address or size", c, n)
		if v2 := read(img, a.Addr, c, a.DataOrg, a.Signed); monotonic(v2) {
			return set("AX01", Medium, msg+"; size "+fmt.Sprint(c)+" is monotonic", &Fix{Points: &c})
		}
		return set("AX01", None, msg, nil)
	case delta && !sub:
		if fd := r5(a, n, img, set); fd != nil {
			return fd
		}
		return set("XR01", None, fmt.Sprintf("%s axis that is not increasing from 0 or more when read as \"EEPROM, subtract\": check address, size or type", a.DataSource), nil)
	case !delta && !monotonic(v):
		if fd := r5(a, n, img, set); fd != nil {
			return fd
		}
	}
	return nil
}

// r5 looks for a count byte and monotonic axis a few bytes from the stored
// address. Low confidence; fix applies only with --only (or --min-confidence low).
func r5(a *kp.Axis, n int, img []byte, set func(rule, conf, msg string, fix *Fix) *Finding) *Finding {
	if a.DataOrg.Width() != 1 || n < 2 {
		return nil
	}
	for _, d := range []int{1, -1, 2, -2, 3, -3, 4, -4} {
		cand := int64(a.Addr) + int64(d)
		if cand < 1 || cand+int64(n) > int64(len(img)) {
			continue
		}
		caddr := uint32(cand)
		if int(img[caddr-1]) != n {
			continue
		}
		if !monotonic(read(img, caddr, n, a.DataOrg, a.Signed)) {
			continue
		}
		return set("AX02", Low, fmt.Sprintf("count %d and monotonic axis at 0x%x (%+d from stored)", n, caddr, d), &Fix{Addr: &caddr})
	}
	return nil
}

// countDisagrees reports an 8-bit axis whose previous byte is not its point
// count. That byte is a count when it is a plausible size, 1 through 24, or
// when the axis declares a data header. A bare 0 or 255 is not a header.
func countDisagrees(a *kp.Axis, prev *int, n int) bool {
	if prev == nil || *prev == n {
		return false
	}
	if a.DataHeader != 0 {
		return true
	}
	return *prev >= 1 && *prev <= 24
}

// subtracted returns the points WinOLS 2.24 displays for an "EEPROM,
// subtract" axis of w-byte values: point i = 2^(8w) - (v[i] + ... + v[n-1]).
func subtracted(v []int64, w int) []int64 {
	s := make([]int64, len(v))
	t := int64(1) << (8 * w)
	for i := len(v) - 1; i >= 0; i-- {
		t -= v[i]
		s[i] = t
	}
	return s
}

// mapBytes is the byte length of a map's data, or 0 if unknown.
func mapBytes(m *kp.Map) int { return int(m.Cols) * int(m.Rows) * m.DataOrg.Width() }

// mapSpan is one map's data range [start, end).
type mapSpan struct{ start, end uint32 }

// mapSpans are the data ranges of maps with a known length.
func mapSpans(maps []*kp.Map) []mapSpan {
	var s []mapSpan
	for _, m := range maps {
		if n := mapBytes(m); n > 0 {
			s = append(s, mapSpan{m.Start, m.Start + uint32(n)})
		}
	}
	return s
}

// axisInOther reports whether an axis of r overlaps a map other than m.
// The same start and end is m itself, or the same region defined twice.
func axisInOther(r Record, m *kp.Map, spans []mapSpan) bool {
	self := mapSpan{m.Start, m.Start + uint32(mapBytes(m))}
	for i, ax := range r.Axes {
		a0, a1 := ax.Addr, ax.Addr+uint32(r.Counts[i]*ax.Bits/8)
		for _, s := range spans {
			if s != self && a0 < s.end && s.start < a1 {
				return true
			}
		}
	}
	return false
}

// checkOverlap applies rule MP02: two maps whose data spans share a byte.
// Spans that only touch are not a finding. A map with no length is skipped.
// A same-span pair is allowed when the display differs, or when the same map
// is filed in another folder.
func checkOverlap(maps []*kp.Map) []Finding {
	type span struct {
		m *kp.Map
		n int
	}
	var spans []span
	for _, m := range maps {
		if n := mapBytes(m); n > 0 {
			spans = append(spans, span{m, n})
		}
	}
	var out []Finding
	for i := 0; i < len(spans); i++ {
		for j := i + 1; j < len(spans); j++ {
			a, b := spans[i], spans[j]
			if a.m.Start > b.m.Start || a.m.Start == b.m.Start && a.m.Index > b.m.Index {
				a, b = b, a
			}
			ae, be := a.m.Start+uint32(a.n), b.m.Start+uint32(b.n)
			if a.m.Start >= be || b.m.Start >= ae {
				continue
			}
			if a.m.Start == b.m.Start && a.n == b.n && allowedAlias(a.m, b.m) {
				continue
			}
			kind := "different starts"
			switch {
			case a.m.Start == b.m.Start && a.n == b.n:
				kind = "same span"
			case a.m.Start == b.m.Start:
				kind = "same start with a different span"
			}
			out = append(out, Finding{
				ID:         fmt.Sprintf("MP02@0x%x:%d:%d:0x%x:%d:%d", a.m.Start, a.n, a.m.Index, b.m.Start, b.n, b.m.Index),
				Rule:       "MP02",
				Confidence: None,
				Message:    fmt.Sprintf("%s at 0x%x and %s at 0x%x: %s", mapLabel(a.m), a.m.Start, mapLabel(b.m), b.m.Start, kind),
				Addr:       a.m.Start,
				Points:     a.n,
				Maps: []AxisRef{
					{Index: a.m.Index, Key: a.m.Key, ID: a.m.ID, Name: a.m.Name},
					{Index: b.m.Index, Key: b.m.Key, ID: b.m.ID, Name: b.m.Name},
				},
			})
		}
	}
	return out
}

// allowedAlias reports a same-span pair that lint leaves alone: a unit or
// scale alias, or the same map filed in another folder.
func allowedAlias(a, b *kp.Map) bool {
	if displayDiffers(a, b) {
		return true
	}
	return a.ID == b.ID && a.FolderID != b.FolderID && sameLayout(a, b)
}

func displayDiffers(a, b *kp.Map) bool {
	if valueDiffers(a.Value, a.Reciprocal, b.Value, b.Reciprocal) {
		return true
	}
	return axisDisplayDiffers(a.X, b.X) || axisDisplayDiffers(a.Y, b.Y)
}

func axisDisplayDiffers(a, b *kp.Axis) bool {
	return a != nil && b != nil && a.Defined && b.Defined && valueDiffers(a.Value, a.Reciprocal, b.Value, b.Reciprocal)
}

func valueDiffers(a kp.Value, ar bool, b kp.Value, br bool) bool {
	return a.Units != b.Units || a.Factor != b.Factor || a.Offset != b.Offset || ar != br
}

func sameLayout(a, b *kp.Map) bool {
	return a.Rows == b.Rows && a.Cols == b.Cols && a.DataOrg == b.DataOrg && a.Signed == b.Signed && a.Type == b.Type &&
		sameAxisLayout(a.X, b.X) && sameAxisLayout(a.Y, b.Y)
}

func sameAxisLayout(a, b *kp.Axis) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Defined != b.Defined {
		return false
	}
	return !a.Defined || a.Addr == b.Addr && a.DataOrg.Width() == b.DataOrg.Width()
}

func mapLabel(m *kp.Map) string {
	if m.Key != "" {
		return m.Key
	}
	if m.ID != "" {
		return m.ID
	}
	return m.Name
}

// checkEnd applies rule MP01: WinOLS writes a map's end address as start +
// byte length and recomputes it on export, so a different value is stale.
func checkEnd(m *kp.Map) *Finding {
	n := mapBytes(m)
	end := m.Start + uint32(n)
	if n <= 0 || m.End == end {
		return nil
	}
	return &Finding{
		ID: fmt.Sprintf("MP01@0x%x:%d", m.Start, n), Rule: "MP01", Confidence: High,
		Message: fmt.Sprintf("end address 0x%x, but start + %d bytes is 0x%x", m.End, n, end),
		Addr:    m.Start, Points: n, DataOrg: m.DataOrg, Signed: m.Signed, End: ptr(m.End),
		Fix: &Fix{End: &end},
	}
}

// alignCells caps the cells an RC01 map finding shows from each reading.
const alignCells = 16

// checkAlign applies rule RC01 to a map: ME7 stores 16-bit data at even addresses
// only, so integer cells of 16 bits or more at an odd address are
// mislocated; the readings one byte either side are evidence.
func checkAlign(m *kp.Map, img []byte, family string) *Finding {
	n, w := int(m.Cols)*int(m.Rows), m.DataOrg.Width()
	if family != ME7 || w < 2 || m.DataOrg.Float() || m.Start%2 == 0 || n <= 0 {
		return nil
	}
	k := min(n, alignCells)
	cause, rec := mapRecord(m, img)
	fix, conf := recordFix(cause, rec), None
	if fix != nil {
		conf = Low
	}
	return &Finding{
		ID: fmt.Sprintf("RC01@0x%x:%d", m.Start, n*w), Rule: "RC01", Confidence: conf,
		Message: fmt.Sprintf("%d-bit map at an odd address (ME7 stores 16-bit data at even addresses); %s", 8*w, describe(cause, rec)),
		Addr:    m.Start, Points: n * w, DataOrg: m.DataOrg, Signed: m.Signed,
		Values:  read(img, m.Start, k, m.DataOrg, m.Signed),
		Later:   read(img, m.Start+1, k, m.DataOrg, m.Signed),
		Earlier: read(img, m.Start-1, k, m.DataOrg, m.Signed),
		Record:  rec, Cause: cause, Fix: fix,
	}
}

// checkHeader applies rule RC02 to a map: an ME7 curve, map or axis-point
// table record starts with its point counts, one byte per axis, then the
// axes, then the values, each 16-bit field at an even address
// (docs/model.md). A map without image axes whose data reads as such a
// record with its own point counts points at the record start, unless an
// axis falls in another map.
func checkHeader(m *kp.Map, img []byte, family string, spans []mapSpan) *Finding {
	n, w := int(m.Cols), m.DataOrg.Width()
	if family != ME7 || n < 2 || w == 0 || m.DataOrg.Float() || imageAxis(m.X, n) || imageAxis(m.Y, int(m.Rows)) {
		return nil
	}
	counts := mapCounts(m)
	if len(counts) == 1 {
		for _, h := range []int{1, 2} {
			if c := read(img, m.Start-uint32(h), 1, intType(h), false); m.Start >= uint32(h) && c != nil && c[0] == int64(n) {
				return nil // already after its count, as an axis-point table whose first point is n
			}
		}
	}
	for _, l := range layouts {
		r, ok := inline(img, m.Start, l, w)
		if len(l) != len(counts) || !ok || !sameCounts(r.Counts, counts) || axisInOther(r, m, spans) {
			continue
		}
		fix := recordFix(RecordStart, &r)
		return &Finding{
			ID: fmt.Sprintf("RC02@0x%x:%d", m.Start, mapBytes(m)), Rule: "RC02", Confidence: Low,
			Message: fmt.Sprintf("map without image axes starts on its own point counts and monotonic axes; %s", describe(RecordStart, &r)),
			Addr:    m.Start, Points: mapBytes(m), DataOrg: m.DataOrg, Signed: m.Signed,
			Values: read(img, r.Axes[0].Addr, r.Counts[0], intType(r.Axes[0].Bits/8), false),
			Record: &r, Cause: RecordStart, Fix: fix,
		}
	}
	return nil
}

// checkLateTables applies rule RC03: an ME7 8-bit axis-point table read one
// byte late, with its length taken from its first point. A table that
// another map uses as an axis is confirmed. Tables no map uses match the
// same bytes by chance, so they count only when a confirmed table in the
// file has the wrong length.
func checkLateTables(maps []*kp.Map, img []byte, add func(*Finding, *kp.Map, string)) {
	starts, used, confirmed := map[uint32]bool{}, map[uint32]bool{}, map[uint32]bool{}
	for _, m := range maps {
		starts[m.Start] = true
		for _, u := range []struct {
			a *kp.Axis
			n int
		}{{m.X, int(m.Cols)}, {m.Y, int(m.Rows)}} {
			if !imageAxis(u.a, u.n) {
				continue
			}
			a := u.a.Addr
			used[a] = true
			if u.a.DataOrg.Width() == 1 && a >= 1 && uint64(a) <= uint64(len(img)) && int(img[a-1]) == u.n {
				confirmed[a] = true
			}
		}
	}
	shifted := false
	var unused []func()
	for _, m := range maps {
		s, n := m.Start, int(m.Cols)
		if m.DataOrg.Width() != 1 || m.Rows != 1 || m.X != nil && m.X.Defined && m.X.DataSource.FromImage() || s < 2 || uint64(s) > uint64(len(img)) ||
			n != int(img[s-1]) || starts[s-1] || starts[s-2] {
			continue
		}
		c := int(img[s-2])
		v := read(img, s-1, c, m.DataOrg, m.Signed)
		if c < 2 || !monotonic(v) {
			continue
		}
		what := "unused table"
		if confirmed[s-1] {
			what = "confirmed by a map axis"
		} else if c > maxPoints || used[s-1] || used[s] {
			continue
		}
		r := &Record{Start: s - 2, Counts: []int{c}, Axes: []RecordAxis{{s - 1, 8}}, Values: s - 1}
		fd := &Finding{
			ID: fmt.Sprintf("RC03@0x%x:%d", s, n), Rule: "RC03", Confidence: Low,
			Message: fmt.Sprintf("%s; stored length %d is its first point; %s", what, n, describe(TableLate, r)),
			Addr:    s, Points: n, DataOrg: m.DataOrg, Signed: m.Signed,
			Earlier: v, CountByte: &c, Record: r, Cause: TableLate,
			Fix: &Fix{Start: ptr(s - 1), Points: ptr(c)},
		}
		if confirmed[s-1] {
			shifted = shifted || n != c && !ignores(m, "RC03")
			add(fd, m, "")
		} else {
			unused = append(unused, func() { add(fd, m, "") })
		}
	}
	if shifted {
		for _, f := range unused {
			f()
		}
	}
}

func ptr[T any](v T) *T { return &v }

// read returns n raw values at addr, or nil if they don't fit in the image.
func read(img []byte, addr uint32, n int, t kp.DataOrg, signed bool) []int64 {
	w := t.Width()
	end := uint64(addr) + uint64(n*w)
	if end > uint64(len(img)) {
		return nil
	}
	v := make([]int64, n)
	for i := range v {
		b := img[int(addr)+i*w : int(addr)+(i+1)*w]
		var u uint64
		for j := range w {
			k := j
			if !t.LE() {
				k = w - 1 - j
			}
			u |= uint64(b[k]) << (8 * j)
		}
		if signed && u&(1<<(8*w-1)) != 0 {
			v[i] = int64(u) - int64(1)<<(8*w)
		} else {
			v[i] = int64(u)
		}
	}
	return v
}

func allEqual(v []int64) bool {
	for _, x := range v[1:] {
		if x != v[0] {
			return false
		}
	}
	return true
}

func increasing(v []int64) bool {
	for i := 1; i < len(v); i++ {
		if v[i] <= v[i-1] {
			return false
		}
	}
	return true
}

func decreasing(v []int64) bool {
	for i := 1; i < len(v); i++ {
		if v[i] >= v[i-1] {
			return false
		}
	}
	return true
}

func monotonic(v []int64) bool { return v != nil && (increasing(v) || decreasing(v)) }

// Select returns the findings to apply: those named in only (if any), else
// those whose rule is in rules (if any) with at least confidence min.
func Select(fs []Finding, rules, only []string, min string) []Finding {
	var out []Finding
	for _, f := range fs {
		switch {
		case f.Fix == nil:
		case len(only) > 0:
			if slices.Contains(only, f.ID) {
				out = append(out, f)
			}
		case (len(rules) == 0 || slices.Contains(rules, f.Rule)) && AtLeast(f.Confidence, min):
			out = append(out, f)
		}
	}
	return out
}

// Apply makes each finding's fix on every map or map axis it names. It fails
// if one no longer has the finding's address and size, so a stale findings
// file can't change the wrong map.
func Apply(f *kp.File, fs []Finding) error {
	byIndex := map[int]*kp.Map{}
	for _, m := range f.Project.Maps {
		byIndex[m.Index] = m
	}
	for _, fd := range fs {
		if fd.Fix == nil {
			return fmt.Errorf("%s: no fix to apply", fd.ID)
		}
		for _, ref := range fd.Maps {
			m := byIndex[ref.Index]
			if m == nil {
				return fmt.Errorf("%s: no map with index %d", fd.ID, ref.Index)
			}
			if ref.Axis == "" {
				if m.Start != fd.Addr || mapBytes(m) != fd.Points {
					return fmt.Errorf("%s: map %d (%s) no longer matches", fd.ID, ref.Index, ref.ID)
				}
				if fd.Fix.Start != nil {
					m.Start = *fd.Fix.Start
					if nb := mapBytes(m); nb > 0 {
						m.End = m.Start + uint32(nb)
					}
				}
				if fd.Fix.Points != nil {
					if m.Type == kp.OrgSingle {
						m.Type = kp.OrgOneD
						m.X.Defined, m.X.DataSource = true, kp.DSOrdinal
					}
					setAxisPoints(m, "x", *fd.Fix.Points)
				}
				if fd.Fix.End != nil {
					m.End = *fd.Fix.End
				}
				continue
			}
			a, n := m.X, m.Cols
			if ref.Axis == "y" {
				a, n = m.Y, m.Rows
			}
			if a == nil || a.Addr != fd.Addr || int(n) != fd.Points {
				return fmt.Errorf("%s: map %d (%s) %s axis no longer matches", fd.ID, ref.Index, ref.ID, ref.Axis)
			}
			if fd.Fix.DataSource != nil {
				a.DataSource = *fd.Fix.DataSource
			}
			if fd.Fix.Signed != nil {
				a.Signed = *fd.Fix.Signed
			}
			if fd.Fix.Addr != nil {
				a.Addr = *fd.Fix.Addr
			}
			if fd.Fix.DataOrg != nil {
				a.DataOrg = *fd.Fix.DataOrg
				a.Width = int32(fd.Fix.DataOrg.Width())
			}
			if fd.Fix.Points != nil {
				setAxisPoints(m, ref.Axis, *fd.Fix.Points)
			}
		}
	}
	return nil
}

// recordFix proposes an RC01/RC02 change from the cause and record. Low
// confidence; apply with --only or --min-confidence low.
func recordFix(cause string, r *Record) *Fix {
	if r == nil {
		return nil
	}
	switch cause {
	case ValuesPad, TableLate, RecordStart:
		if r.Values == 0 {
			return nil
		}
		v := r.Values
		return &Fix{Start: &v}
	case AxisPad:
		if len(r.Axes) == 0 {
			return nil
		}
		a := r.Axes[0].Addr
		return &Fix{Addr: &a}
	case AxisWidth:
		if len(r.Axes) == 0 {
			return nil
		}
		a := r.Axes[0].Addr
		t := kp.DataOrg(1)
		return &Fix{Addr: &a, DataOrg: &t}
	}
	return nil
}

// setAxisPoints sets a map's cols or rows to n, keeps storage order in step,
// and sets the end address to start plus the new byte length.
func setAxisPoints(m *kp.Map, axis string, n int) {
	if axis == "y" {
		m.Rows = int32(n)
	} else {
		m.Cols = int32(n)
	}
	m.StoredCols, m.StoredRows = m.Cols, m.Rows
	if m.Type == kp.OrgTwoDInv {
		m.StoredCols, m.StoredRows = m.Rows, m.Cols
	}
	if nb := mapBytes(m); nb > 0 {
		m.End = m.Start + uint32(nb)
	}
}
