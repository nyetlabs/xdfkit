package kp

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// codec walks one buffer (the file, or the inflated "intern" entry for v2 maps)
// in either direction, so every record layout is written once. Decoding fails
// on any value it could not re-encode to the same bytes.
//
// Records are Go structs coded field by field, in declaration order, by
// reflection. Integers are little-endian, bools one byte (0 or 1), strings
// length-prefixed ISO-8859-15 (see str), arrays element by element. Field tag
// `kp:"opt,opt..."` options:
//
//   - not stored (derived or bookkeeping); unexported fields are skipped too
//     v1         walk for 1xx
//     v2         walk for 2xx/3xx/5xx/8xx (and V2-hybrid project/zip)
//     v2only     walk for non-OLS5 2xx/3xx (and V2-hybrid project/zip) only
//     ols5       walk for 5xx/8xx only
//     hybrid     V2-hybrid intern only (layout forced to V1 there); ORs with v1/v2/…
//     len=N      Hex: N raw bytes
//     count      slice: int32 element count, then the elements
//     bytes      slice: int32 byte length, then the elements
//     rest       Hex: everything up to the end of the buffer
//     hook       coded by the struct's hook method
//
// A struct implementing checker has check called after its fields are coded.
type codec struct {
	b         []byte
	pos       int
	enc       bool
	layout    Layout
	headerID  int32     // decimal header id
	headerLen int32     // file length at 0x14; 0 on 1xx and V2 hybrids
	hybrid    bool      // V2 hybrid (HeaderLen 0): V1-sized header and V1 map records
	sizes     ols5Sizes // OLS5 trailer / MarkedExtra lengths from ols5SizesFor

	// Offset lookup: path is the JSON path of the field being coded, tracked
	// only while want is set; found collects the offsets of wanted paths.
	want  map[string]bool
	path  string
	found map[string]Location
	block bool // coding the v2/OLS5 map block
}

// Location is where a field is stored: in the file, or for v2 maps in the
// inflated map block.
type Location struct {
	Off        int
	InMapBlock bool
}

// hooker codes the fields of its struct tagged `kp:"hook"`.
type hooker interface{ hook(c *codec, field string) }

// checker validates or derives fields after its struct is coded.
type checker interface{ check(c *codec) }

// sub returns a codec for another buffer that shares c's layout and offset lookup.
func (c *codec) sub(b []byte) *codec {
	return &codec{b: b, enc: c.enc, layout: c.layout, headerID: c.headerID, headerLen: c.headerLen, hybrid: c.hybrid, sizes: c.sizes, want: c.want, path: c.path, found: c.found, block: true}
}

// Layout bits for field.layouts. Tag "v2" sets maskV2|maskOLS5; "v2only" is maskV2.
const (
	maskV1   = 1 << V1
	maskV2   = 1 << V2
	maskOLS5 = 1 << OLS5
)

type field struct {
	index      int
	goName     string
	name       string // JSON name
	layouts    uint8  // bit mask of Layout values; 0 means every layout (unless onHybrid)
	n          int
	skip, hook bool
	count      bool
	bytes      bool
	rest       bool
	onHybrid   bool // tag "hybrid": V2-hybrid map block
}

// include reports whether f is coded on c. Layout tags and "hybrid" combine with OR.
// A field with no layout or "hybrid" tags is coded on every walk.
func (f field) include(c *codec) bool {
	if f.layouts == 0 && !f.onHybrid {
		return true
	}
	if f.layouts != 0 && f.layouts&(1<<c.layout) != 0 {
		return true
	}
	return f.onHybrid && c.hybrid && c.block
}

var fieldCache sync.Map // reflect.Type -> []field

func fieldsOf(t reflect.Type) []field {
	if fs, ok := fieldCache.Load(t); ok {
		return fs.([]field)
	}
	var fs []field
	for i := range t.NumField() {
		sf := t.Field(i)
		f := field{index: i, goName: sf.Name, name: strings.Split(sf.Tag.Get("json"), ",")[0]}
		if f.name == "" {
			f.name = sf.Name
		}
		f.skip = !sf.IsExported()
		for _, o := range strings.Split(sf.Tag.Get("kp"), ",") {
			switch o {
			case "":
			case "-":
				f.skip = true
			case "v1":
				f.layouts |= maskV1
			case "v2":
				f.layouts |= maskV2 | maskOLS5
			case "v2only":
				f.layouts |= maskV2
			case "ols5":
				f.layouts |= maskOLS5
			case "hybrid":
				f.onHybrid = true
			case "count":
				f.count = true
			case "bytes":
				f.bytes = true
			case "rest":
				f.rest = true
			case "hook":
				f.hook = true
			default:
				if !strings.HasPrefix(o, "len=") {
					panic(fmt.Sprintf("kp: %s.%s: unknown tag option %q", t, sf.Name, o))
				}
				n, err := strconv.Atoi(o[4:])
				if err != nil {
					panic(fmt.Sprintf("kp: %s.%s: bad tag %q", t, sf.Name, o))
				}
				f.n = n
			}
		}
		fs = append(fs, f)
	}
	fieldCache.Store(t, fs)
	return fs
}

// enter appends name to the decode path and returns the previous path.
func (c *codec) enter(name string) string {
	old := c.path
	switch {
	case old == "":
		c.path = name
	case name[0] == '[':
		c.path = old + name
	default:
		c.path = old + "." + name
	}
	if c.want != nil {
		if _, done := c.found[c.path]; c.want[c.path] && !done {
			c.found[c.path] = Location{c.pos, c.block}
		}
	}
	return old
}

// noteOffset records name as a sibling of the field currently on the path,
// at the current position. Used when a hook codes a field the walker skips.
func (c *codec) noteOffset(name string) {
	if c.want == nil {
		return
	}
	path := name
	if i := strings.LastIndex(c.path, "."); i >= 0 {
		path = c.path[:i+1] + name
	}
	if _, done := c.found[path]; c.want[path] && !done {
		c.found[path] = Location{c.pos, c.block}
	}
}

// field runs fn with name appended to the decode path (for OLS5 hand walks).
func (c *codec) field(name string, fn func()) {
	old := c.enter(name)
	defer func() { c.path = old }()
	fn()
}

// record codes the struct p points to.
func (c *codec) record(p any) { c.structFields(reflect.ValueOf(p).Elem()) }

// list codes the slice p points to, with an element count.
func (c *codec) list(p any) { c.value(reflect.ValueOf(p).Elem(), field{count: true}) }

func (c *codec) structFields(v reflect.Value) {
	// OLS5 Map/Axis bypass reflection: kp tags on those types are unused here;
	// codeOLS5 is the layout source of truth (float Range, name padding, pads).
	if c.layout == OLS5 {
		switch s := v.Addr().Interface().(type) {
		case *Map:
			s.codeOLS5(c)
			if ck, ok := v.Addr().Interface().(checker); ok {
				ck.check(c)
			}
			return
		case *Axis:
			s.codeOLS5(c, false)
			return
		}
	}
	for _, f := range fieldsOf(v.Type()) {
		if f.skip || !f.include(c) {
			continue
		}
		old := c.enter(f.name)
		if f.hook {
			v.Addr().Interface().(hooker).hook(c, f.goName)
		} else {
			c.value(v.Field(f.index), f)
		}
		c.path = old
	}
	if ck, ok := v.Addr().Interface().(checker); ok {
		ck.check(c)
	}
}

func (c *codec) value(v reflect.Value, f field) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		c.value(v.Elem(), f)
	case reflect.Struct:
		c.structFields(v)
	case reflect.Bool:
		x := v.Bool()
		c.bool(&x)
		v.SetBool(x)
	case reflect.Uint8:
		x := byte(v.Uint())
		c.u8(&x)
		v.SetUint(uint64(x))
	case reflect.Int16:
		x := int16(v.Int())
		c.i16(&x)
		v.SetInt(int64(x))
	case reflect.Int32:
		x := int32(v.Int())
		c.i32(&x)
		v.SetInt(int64(x))
	case reflect.Uint32:
		x := uint32(v.Uint())
		c.u32(&x)
		v.SetUint(uint64(x))
	case reflect.Int64:
		x := v.Int()
		c.i64(&x)
		v.SetInt(x)
	case reflect.Float64:
		x := v.Float()
		c.f64(&x)
		v.SetFloat(x)
	case reflect.String:
		x := v.String()
		c.str(&x)
		v.SetString(x)
	case reflect.Array:
		c.elems(v)
	case reflect.Slice:
		c.slice(v, f)
	default:
		panic(fmt.Sprintf("kp: can't code %s", v.Type()))
	}
}

func (c *codec) slice(v reflect.Value, f field) {
	switch {
	case f.n > 0 || f.rest:
		h := v.Addr().Interface().(*Hex)
		if f.rest && !c.enc {
			f.n = len(c.b) - c.pos
		} else if f.rest {
			f.n = len(*h)
		}
		c.raw(h, f.n)
		return
	case f.count:
		n := c.count(v.Len())
		if !c.enc {
			v.Set(reflect.MakeSlice(v.Type(), n, n))
		}
	case f.bytes:
		if h, ok := v.Addr().Interface().(*Hex); ok {
			c.hexBytes(h, 1)
			return
		}
		size := int(v.Type().Elem().Size())
		n := c.count(v.Len() * size)
		if n%size != 0 {
			c.pos -= 4
			c.fail("list length %d is not a multiple of %d", n, size)
		}
		if !c.enc {
			v.Set(reflect.MakeSlice(v.Type(), n/size, n/size))
		}
	default:
		panic(fmt.Sprintf("kp: slice %s needs len=, count, bytes or rest", v.Type()))
	}
	c.elems(v)
}

func (c *codec) elems(v reflect.Value) {
	for i := range v.Len() {
		old := c.enter("[" + strconv.Itoa(i) + "]")
		c.value(v.Index(i), field{})
		c.path = old
	}
}

// ParseError reports where decoding or encoding stopped.
type ParseError struct {
	Pos        int
	Path       string // JSON-ish field path (e.g. project.maps[3])
	InMapBlock bool   // Pos is in the inflated intern buffer, not the file
	HeaderID   int32  // decimal header id, once read
	HeaderLen  int32  // value at 0x14, once read
	Msg        string
	ContextOff int    // file/intern offset of Context[0]
	Context    []byte // bytes around Pos for diagnostics
}

func (e *ParseError) Error() string {
	where := fmt.Sprintf("@0x%x", e.Pos)
	if e.InMapBlock {
		where += " (intern)"
	}
	if e.HeaderID != 0 {
		where += fmt.Sprintf(" header %d headerLen %d", e.HeaderID, e.HeaderLen)
	}
	if e.Path != "" {
		return fmt.Sprintf("%s %s: %s", where, e.Path, e.Msg)
	}
	return fmt.Sprintf("%s: %s", where, e.Msg)
}

func (c *codec) fail(format string, a ...any) {
	const radius = 32
	start := c.pos - radius
	if start < 0 {
		start = 0
	}
	end := c.pos + radius
	if end > len(c.b) {
		end = len(c.b)
	}
	pe := &ParseError{
		Pos:        c.pos,
		Path:       c.path,
		InMapBlock: c.block,
		Msg:        fmt.Sprintf(format, a...),
		ContextOff: start,
		Context:    append([]byte(nil), c.b[start:end]...),
	}
	if c.layout != 0 {
		pe.HeaderID = c.headerID
		pe.HeaderLen = c.headerLen
	}
	panic(pe)
}

// catch turns a codec panic into *err.
func catch(err *error) {
	if p := recover(); p != nil {
		pe, ok := p.(*ParseError)
		if !ok {
			panic(p)
		}
		*err = pe
	}
}

func (c *codec) take(n int) []byte {
	if n < 0 || c.pos+n > len(c.b) {
		c.fail("short read: need %d bytes, %d left", n, len(c.b)-c.pos)
	}
	v := c.b[c.pos : c.pos+n : c.pos+n]
	c.pos += n
	return v
}

func (c *codec) put(v ...byte) {
	c.b = append(c.b, v...)
	c.pos = len(c.b)
}

// Hex is a raw byte run, shown as hex in JSON. All zeros counts as
// zero (omitzero); a fixed-length run encodes empty as zeros.
type Hex []byte

func (h Hex) IsZero() bool { return !slices.ContainsFunc(h, func(b byte) bool { return b != 0 }) }

func (h Hex) MarshalJSON() ([]byte, error) { return json.Marshal(hex.EncodeToString(h)) }

func (h *Hex) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := hex.DecodeString(s)
	*h = v
	return err
}

func (c *codec) raw(p *Hex, n int) {
	if c.enc {
		if len(*p) == 0 {
			c.put(make([]byte, n)...)
			return
		}
		if len(*p) != n {
			c.fail("raw block: have %d bytes, layout needs %d", len(*p), n)
		}
		c.put(*p...)
	} else {
		*p = append(Hex(nil), c.take(n)...)
	}
}

// opaque keeps the bytes walk consumes as one raw block.
func (c *codec) opaque(p *Hex, walk func()) {
	if c.enc {
		c.put(*p...)
		return
	}
	start := c.pos
	walk()
	*p = append(Hex(nil), c.b[start:c.pos]...)
}

func (c *codec) u8(p *byte) {
	if c.enc {
		c.put(*p)
	} else {
		*p = c.take(1)[0]
	}
}

func (c *codec) bool(p *bool) {
	var v byte
	if *p {
		v = 1
	}
	c.u8(&v)
	if v > 1 {
		c.pos--
		c.fail("bool byte 0x%x", v)
	}
	*p = v == 1
}

func (c *codec) i16(p *int16) {
	if c.enc {
		c.put(binary.LittleEndian.AppendUint16(nil, uint16(*p))...)
	} else {
		*p = int16(binary.LittleEndian.Uint16(c.take(2)))
	}
}

func (c *codec) u32(p *uint32) {
	if c.enc {
		c.put(binary.LittleEndian.AppendUint32(nil, *p)...)
	} else {
		*p = binary.LittleEndian.Uint32(c.take(4))
	}
}

func (c *codec) i32(p *int32) {
	v := uint32(*p)
	c.u32(&v)
	*p = int32(v)
}

// mirrorI32 codes Backwards as an int32 that must be 0 or 1 (v2 and OLS5).
func (c *codec) mirrorI32(p *bool) {
	var v int32
	if *p {
		v = 1
	}
	c.i32(&v)
	if v != 0 && v != 1 {
		c.pos -= 4
		c.fail("backwards int32 %d", v)
	}
	*p = v == 1
}

// hexBytes codes a length-prefixed byte blob. When elemSize > 1, n must be a
// multiple of elemSize (axis Values are 4 bytes per point).
func (c *codec) hexBytes(p *Hex, elemSize int) {
	n := c.count(len(*p))
	if elemSize > 1 && n%elemSize != 0 {
		c.pos -= 4
		c.fail("list length %d is not a multiple of %d", n, elemSize)
	}
	if c.enc {
		c.put(*p...)
		return
	}
	*p = append(Hex(nil), c.take(n)...)
}

func (c *codec) u64(p *uint64) {
	if c.enc {
		c.put(binary.LittleEndian.AppendUint64(nil, *p)...)
	} else {
		*p = binary.LittleEndian.Uint64(c.take(8))
	}
}

func (c *codec) i64(p *int64) {
	v := uint64(*p)
	c.u64(&v)
	*p = int64(v)
}

func (c *codec) f64(p *float64) {
	v := math.Float64bits(*p)
	c.u64(&v)
	*p = math.Float64frombits(v)
}

// count codes an element count: written from n, returned when read.
func (c *codec) count(n int) int {
	v := int32(n)
	c.i32(&v)
	if v < 0 {
		c.pos -= 4
		c.fail("negative count %d", v)
	}
	return int(v)
}

func (c *codec) term(what string) {
	v := int32(-1)
	c.i32(&v)
	if v != -1 {
		c.pos -= 4
		c.fail("missing terminator %s (got 0x%x)", what, uint32(v))
	}
}

// str codes a length-prefixed ISO-8859-15 string; non-empty strings carry a trailing NUL.
// Empty strings are length 0, or on OLS5 also length -1.
func (c *codec) str(p *string) { c.strOpt(p, true) }

// strRaw is str without a trailing NUL (OLS5 value/axis strings, outer filename).
func (c *codec) strRaw(p *string) { c.strOpt(p, false) }

func (c *codec) strOpt(p *string, nul bool) {
	if c.enc {
		b, err := toLatin9(*p)
		if err != nil {
			c.fail("%v", err)
		}
		c.count(len(b))
		if len(b) > 0 {
			if nul {
				c.put(append(b, 0)...)
			} else {
				c.put(b...)
			}
		}
		return
	}
	var n int32
	c.i32(&n)
	if n < 0 {
		// 503 and 597 empty strings use a negative length (no NUL): -1, and -3 on 503.
		// 113, 116, 292, and 329 use 0, and -1 is a terminator.
		if c.layout == OLS5 {
			*p = ""
			return
		}
		c.pos -= 4
		c.fail("negative count %d", n)
	}
	if n == 0 {
		*p = ""
		return
	}
	if int(n) > len(c.b)-c.pos {
		c.pos -= 4
		c.fail("bad string length %d", n)
	}
	*p = latin9(c.take(int(n)))
	if !nul {
		return
	}
	if c.take(1)[0] != 0 {
		c.pos--
		c.fail("string not NUL terminated")
	}
}

var latin9Diff = map[byte]rune{
	0xa4: '€', 0xa6: 'Š', 0xa8: 'š', 0xb4: 'Ž', 0xb8: 'ž', 0xbc: 'Œ', 0xbd: 'œ', 0xbe: 'Ÿ',
}

var latin9Rev = func() map[rune]byte {
	m := make(map[rune]byte, len(latin9Diff))
	for b, r := range latin9Diff {
		m[r] = b
	}
	return m
}()

func latin9(b []byte) string {
	rs := make([]rune, len(b))
	for i, c := range b {
		if r, ok := latin9Diff[c]; ok {
			rs[i] = r
		} else {
			rs[i] = rune(c)
		}
	}
	return string(rs)
}

func toLatin9(s string) ([]byte, error) {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if v, ok := latin9Rev[r]; ok {
			b = append(b, v)
		} else if _, taken := latin9Diff[byte(r)]; r < 0x100 && !taken {
			b = append(b, byte(r))
		} else {
			return nil, fmt.Errorf("%q: %U is not in ISO-8859-15", s, r)
		}
	}
	return b, nil
}
