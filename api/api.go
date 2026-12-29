// Package api is the one surface every binding uses (docs/design.md, Bindings):
// the CLI, the planned rpc mode, the C ABI library and WebAssembly. Each method
// takes input bytes plus a request and returns output bytes plus a response.
// Go callers use the typed functions; the other surfaces go through Call, where
// requests and responses are canonical JSON. Nothing here touches files or the
// console.
package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"runtime/debug"
	"strings"

	"go.nyet.org/xdfkit/a2l"
	"go.nyet.org/xdfkit/canon"
	"go.nyet.org/xdfkit/dam"
	"go.nyet.org/xdfkit/kp"
	"go.nyet.org/xdfkit/lint"
	"go.nyet.org/xdfkit/model"
	"go.nyet.org/xdfkit/olscsv"
	"go.nyet.org/xdfkit/xdf"
)

// Version is set from git describe by the Makefile. Do not edit it here.
var Version = "dev"

// Formats. CSV is WinOLS map-list (read/write). YAML is the model JSON in YAML syntax.
const (
	JSON  = "json"
	YAML  = "yaml"
	KP    = "kp"
	CSV   = "csv"
	XDF   = "xdf"
	A2L   = "a2l"
	DAMOS = "damos"
)

// ConvertRequest selects the output format; the input format is detected.
// Name is the input's file name, recorded in the model's provenance. Template
// is a KP file for KP output from model JSON: KP fields the model doesn't
// carry come from it (docs/model.md). Image is the flash image: CSV scan
// columns, JSON object extremes, and XDF (file size; static subtract-axis
// labels when StaticAxes is set). Title is the XDF definition title (default:
// Name without its extension). Meta is the metadata file of an XDF input
// (docs/stamp-and-metadata.md). Origin, for KP, XDF, A2L, DAMOS or WinOLS CSV
// input, is where its definitions came from (model.Origins), recorded in the
// provenance; it defaults to manual, or for an XDF to its metadata file's, or
// for A2L and DAMOS to the format's own origin. Tuner is a category table
// (schema 2: each category name maps to its map names): only its maps and the
// objects their axes point at are kept, filed under its categories.
type ConvertRequest struct {
	To         string `json:"to"`
	Name       string `json:"name,omitempty"`
	Template   []byte `json:"template,omitempty"`
	Image      []byte `json:"image,omitempty"`
	Title      string `json:"title,omitempty"`
	Meta       []byte `json:"meta,omitempty"`
	Origin     string `json:"origin,omitempty"`
	Tuner      []byte `json:"tuner,omitempty"`
	StaticAxes bool   `json:"staticAxes,omitempty"`
}

// ConvertResponse reports what was converted and any warnings. Meta is the
// metadata file that goes with XDF output.
type ConvertResponse struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	Warnings []string `json:"warnings,omitempty"`
	Meta     []byte   `json:"meta,omitempty"`
}

// Convert converts a KP file, an A2L file, a DAMOS file, a WinOLS CSV, a model
// JSON or YAML document (docs/model.md) or an XDF, with its metadata file if
// given, into To (json, yaml, kp, csv or xdf). JSON and YAML output is the
// stamped canonical model. Name, the input's file name, goes into its
// provenance. KP input to KP output is re-encoded as is. XDF output comes with
// its metadata file. Loading a document whose stamp is mixed or unknown, an
// XDF edited since its metadata file was written, or a template other than the
// file the model was read from, adds a warning. An edited stamp is used as
// written and does not warn.
func Convert(in []byte, req ConvertRequest) ([]byte, ConvertResponse, error) {
	resp := ConvertResponse{From: Detect(in), To: req.To}
	if req.Meta != nil && resp.From != XDF {
		return nil, resp, errors.New("a metadata file applies only to XDF input")
	}
	if req.Template != nil && (req.To != KP || resp.From == KP) {
		return nil, resp, errors.New("a template applies only to KP output from a model document")
	}
	if req.Image != nil && req.To != CSV && req.To != JSON && req.To != XDF {
		return nil, resp, errors.New("an image applies only to csv, json and XDF output")
	}
	if req.Title != "" && req.To != XDF {
		return nil, resp, errors.New("a title applies only to XDF output")
	}
	if req.StaticAxes && req.To != XDF {
		return nil, resp, errors.New("static axes apply only to XDF output")
	}
	if req.Origin != "" && resp.From != XDF && resp.From != A2L && resp.From != DAMOS && resp.From != CSV && (resp.From != KP || req.To == KP) {
		return nil, resp, errors.New("an origin applies only to a model converted from KP, XDF, A2L, DAMOS or CSV")
	}
	var tuner *model.CategoryTable
	if req.Tuner != nil {
		if req.To == KP && resp.From == KP {
			return nil, resp, errors.New("a category table applies only to a converted model")
		}
		var err error
		if tuner, err = model.ParseCategoryTable(req.Tuner); err != nil {
			return nil, resp, err
		}
	}
	if resp.From == KP && req.To == KP {
		f, err := kp.Parse(in)
		if err != nil {
			return nil, resp, err
		}
		out, err := f.Encode()
		return out, resp, err
	}
	m, warnings, err := loadModel(in, req.Name, req.Meta)
	resp.Warnings = warnings
	if err != nil {
		return nil, resp, err
	}
	if req.Origin != "" {
		m.Provenance.Origin = req.Origin
		if err := m.Check(); err != nil {
			return nil, resp, err
		}
	}
	if tuner != nil {
		if err := m.Tuner(tuner); err != nil {
			return nil, resp, err
		}
	}
	if req.To == CSV {
		out, err := olscsv.Write(m, req.Image)
		return out, resp, err
	}
	if req.To == XDF {
		title := req.Title
		if title == "" {
			title = strings.TrimSuffix(req.Name, path.Ext(req.Name))
		}
		out, err := writeXDF(m, req.Image, title, req.StaticAxes)
		if err != nil {
			return nil, resp, err
		}
		resp.Meta, err = xdf.Meta(m, out, "xdfkit "+Version)
		return out, resp, err
	}
	if req.Image != nil && req.To == JSON {
		if err := model.ApplyScan(m, req.Image); err != nil {
			return nil, resp, err
		}
	}
	var t *kp.File
	if req.Template != nil {
		if t, err = kp.Parse(req.Template); err != nil {
			return nil, resp, fmt.Errorf("template: %w", err)
		}
		sum := sha256.Sum256(req.Template)
		if m.Provenance == nil || m.Provenance.SHA256 != hex.EncodeToString(sum[:]) {
			resp.Warnings = append(resp.Warnings, "template is not the file the model was read from")
		}
	}
	out, err := encodeModel(m, req.To, t)
	return out, resp, err
}

func writeXDF(m *model.Model, image []byte, title string, static bool) ([]byte, error) {
	if static {
		return xdf.WriteLabels(m, image, title)
	}
	return xdf.Write(m, image, title)
}

// MergeRequest is the request for Merge. The base definition is the input.
// Incoming is the second definition; empty, with Smart, only folds the base.
// Meta and IncomingMeta are the metadata files of XDF inputs. Smart, Update
// and Overwrite are --smart, --update and --overwrite. Description is
// --description (keep, fill or replace) and Comment is --comment (keep,
// append or replace); empty selects the mode default. To is the output
// format (json, yaml, kp or xdf; default json). Image and Title apply to XDF
// output, as in Convert. -n is the CLI: Merge always returns the result.
type MergeRequest struct {
	To           string `json:"to,omitempty"`
	Name         string `json:"name,omitempty"`
	Incoming     []byte `json:"incoming,omitempty"`
	IncomingName string `json:"incomingName,omitempty"`
	Meta         []byte `json:"meta,omitempty"`
	IncomingMeta []byte `json:"incomingMeta,omitempty"`
	Smart        bool   `json:"smart,omitempty"`
	Update       bool   `json:"update,omitempty"`
	Overwrite    bool   `json:"overwrite,omitempty"`
	Description  string `json:"description,omitempty"`
	Comment      string `json:"comment,omitempty"`
	Image        []byte `json:"image,omitempty"`
	Title        string `json:"title,omitempty"`
	StaticAxes   bool   `json:"staticAxes,omitempty"`
}

// MergeResponse reports the merge. Actions are added, kept, corrected,
// description, comment, units, default, missing, ambiguous, overlap,
// categories, alternate, overwritten and skipped. Meta is the metadata file
// that goes with XDF output.
type MergeResponse struct {
	From     string         `json:"from"`
	To       string         `json:"to"`
	Actions  []model.Action `json:"actions,omitempty"`
	Warnings []string       `json:"warnings,omitempty"`
	Meta     []byte         `json:"meta,omitempty"`
}

// Merge folds Incoming into the base definition (docs/design.md). Provenance
// stays the base file's. JSON and YAML output is the stamped model. XDF
// output comes with its metadata file.
func Merge(base []byte, req MergeRequest) ([]byte, MergeResponse, error) {
	to := req.To
	if to == "" {
		to = JSON
	}
	resp := MergeResponse{From: Detect(base), To: to}
	if req.Meta != nil && resp.From != XDF {
		return nil, resp, errors.New("a metadata file applies only to XDF input")
	}
	if len(req.IncomingMeta) > 0 && Detect(req.Incoming) != XDF {
		return nil, resp, errors.New("a metadata file applies only to XDF input")
	}
	if req.Image != nil && to != XDF {
		return nil, resp, errors.New("an image applies only to XDF output")
	}
	if req.Title != "" && to != XDF {
		return nil, resp, errors.New("a title applies only to XDF output")
	}
	if req.StaticAxes && to != XDF {
		return nil, resp, errors.New("static axes apply only to XDF output")
	}
	bm, warnings, err := loadModel(base, req.Name, req.Meta)
	resp.Warnings = warnings
	if err != nil {
		return nil, resp, err
	}
	var inc *model.Model
	if len(req.Incoming) > 0 {
		var ws []string
		inc, ws, err = loadModel(req.Incoming, req.IncomingName, req.IncomingMeta)
		for _, s := range ws {
			resp.Warnings = append(resp.Warnings, "incoming: "+s)
		}
		if err != nil {
			return nil, resp, err
		}
	}
	m, actions, err := model.Merge(bm, inc, model.MergeOptions{
		Smart: req.Smart, Update: req.Update, Overwrite: req.Overwrite,
		Description: req.Description, Comment: req.Comment,
	})
	resp.Actions = actions
	if err != nil {
		return nil, resp, err
	}
	if to == XDF {
		title := req.Title
		if title == "" {
			title = strings.TrimSuffix(req.Name, path.Ext(req.Name))
		}
		out, err := writeXDF(m, req.Image, title, req.StaticAxes)
		if err != nil {
			return nil, resp, err
		}
		resp.Meta, err = xdf.Meta(m, out, "xdfkit "+Version)
		return out, resp, err
	}
	if to == KP {
		for _, o := range m.Objects {
			if len(o.Categories) > 1 || len(o.Alternates) > 0 {
				resp.Warnings = append(resp.Warnings, "KP writes the first category of each map")
				break
			}
		}
	}
	out, err := encodeModel(m, to, nil)
	return out, resp, err
}

// DiffInput is one side of a Diff. Nil Data is an absent file.
type DiffInput struct {
	Data []byte
	Name string
	Meta []byte
}

// IsModel reports whether data looks like a model document of any schema
// version.
func IsModel(data []byte) bool {
	if f := Detect(data); f != JSON && f != YAML {
		return false
	}
	j, err := asJSON(data)
	var h struct{ Schema string }
	return err == nil && json.Unmarshal(j, &h) == nil && strings.HasPrefix(h.Schema, "xdfkit-model/")
}

// Diff compares two definitions (docs/design.md, diff). Model JSON and YAML
// are compared as written.
func Diff(before, after DiffInput) (*model.Delta, []string, error) {
	if before.Data == nil && after.Data == nil {
		return nil, nil, errors.New("no definition to compare")
	}
	var ms [2]*model.Model
	var warnings []string
	for i, in := range []DiffInput{before, after} {
		if in.Data == nil {
			continue
		}
		var err error
		if f := Detect(in.Data); f == JSON || f == YAML {
			ms[i] = new(model.Model)
			var j []byte
			if j, err = asJSON(in.Data); err == nil {
				err = canon.Unmarshal(j, ms[i])
			}
			if err == nil && ms[i].Schema != model.SchemaID {
				err = fmt.Errorf("schema %q, want %q", ms[i].Schema, model.SchemaID)
			}
		} else {
			var ws []string
			ms[i], ws, err = loadModel(in.Data, in.Name, in.Meta)
			warnings = append(warnings, ws...)
		}
		if err != nil {
			return nil, warnings, fmt.Errorf("%s: %w", in.Name, err)
		}
	}
	d, err := model.Diff(ms[0], ms[1])
	if err == nil && !bytes.Equal(before.Data, after.Data) {
		d.Reformatted()
	}
	return d, warnings, err
}

// loadModel reads a KP, A2L or DAMOS file, a model JSON or YAML document, or
// an XDF with its metadata file (nil: none). A mixed or unknown stamp adds a
// warning. An edited stamp is used as written.
func loadModel(in []byte, name string, meta []byte) (*model.Model, []string, error) {
	switch Detect(in) {
	case KP:
		m, err := model.ReadKP(in, name)
		return m, nil, err
	case CSV:
		m, err := olscsv.Read(in, name)
		return m, nil, err
	case A2L:
		return a2l.Read(in, name)
	case DAMOS:
		return dam.Read(in, name)
	case XDF:
		m, warnings, err := xdf.Read(in, meta)
		if err != nil {
			return m, warnings, err
		}
		if meta == nil || m.Provenance == nil || m.Provenance.SHA256 == "" {
			sum := sha256.Sum256(in)
			p := &model.Provenance{Format: XDF, File: name, SHA256: hex.EncodeToString(sum[:])}
			if m.Provenance != nil {
				p.Subset = m.Provenance.Subset
			}
			m.Provenance = p
		}
		if m.Provenance.Origin == "" {
			m.Provenance.Origin = "handmade"
		}
		return m, subsetWarning(m, warnings), nil
	}
	in, err := asJSON(in)
	if err != nil {
		return nil, nil, err
	}
	v, err := Verify(in)
	if err != nil {
		return nil, nil, err
	}
	var warnings []string
	switch v.Status {
	case "clean", "unstamped", "edited":
	default:
		warnings = append(warnings, "stamp "+v.String())
	}
	m := new(model.Model)
	if err := canon.Unmarshal(in, m); err != nil {
		return nil, warnings, err
	}
	m.CleanDisplay()
	return m, subsetWarning(m, warnings), m.Check()
}

// subsetWarning adds a warning when m is a subset (provenance.subset).
func subsetWarning(m *model.Model, warnings []string) []string {
	if m.Provenance != nil && m.Provenance.Subset != nil {
		warnings = append(warnings, m.Provenance.Subset.Kind+" subset of the original definition")
	}
	return warnings
}

// asJSON returns a model document as JSON, converting YAML.
func asJSON(in []byte) ([]byte, error) {
	if Detect(in) == YAML {
		return canon.YAMLToJSON(in)
	}
	return in, nil
}

// load reads a KP file or a model JSON or YAML document as a KP file.
func load(in []byte) (*kp.File, []string, error) {
	if Detect(in) == KP {
		f, err := kp.Parse(in)
		return f, nil, err
	}
	m, warnings, err := loadModel(in, "", nil)
	if err != nil {
		return nil, warnings, err
	}
	f, err := m.KP(nil)
	return f, warnings, err
}

// encodeModel writes m as To; KP output takes the fields the model doesn't
// carry from template (nil: defaults).
func encodeModel(m *model.Model, to string, template *kp.File) ([]byte, error) {
	switch to {
	case JSON, YAML:
		b, err := canon.MarshalStamped(m, "xdfkit "+Version)
		if err != nil || to == JSON {
			return b, err
		}
		return canon.JSONToYAML(b)
	case KP:
		f, err := m.KP(template)
		if err != nil {
			return nil, err
		}
		return f.Encode()
	}
	return nil, fmt.Errorf("unknown output format %q", to)
}

func encode(f *kp.File, to string) ([]byte, error) {
	if to == KP {
		return f.Encode()
	}
	return encodeModel(model.FromKP(f), to, nil)
}

// kpMagic starts every KP file: the length-prefixed "WinOLS File" signature.
var kpMagic = []byte("\x0b\x00\x00\x00WinOLS File")

// Detect names the input format from its contents: json for a JSON object,
// xdf for XML, kp for the KP signature, csv for WinOLS map-list,
// a2l for ASAP2_VERSION or a /begin PROJECT block, damos for an ASAP2DAM
// banner, else yaml.
func Detect(in []byte) string {
	text := bytes.TrimLeft(bytes.TrimPrefix(in, []byte("\uFEFF")), " \t\r\n")
	switch {
	case bytes.HasPrefix(text, []byte("{")):
		return JSON
	case bytes.HasPrefix(text, []byte("<")):
		return XDF
	case bytes.HasPrefix(in, kpMagic):
		return KP
	case bytes.HasPrefix(text, []byte(olscsv.Magic)):
		return CSV
	}
	head := text
	if len(head) > 4096 {
		head = head[:4096]
	}
	switch {
	case bytes.Contains(head, []byte("ASAP2DAM")):
		return DAMOS
	case bytes.Contains(head, []byte("ASAP2_VERSION")), hasA2LProject(head):
		return A2L
	}
	return YAML
}

// hasA2LProject reports a /begin PROJECT block in b, skipping /* */ comments.
// PROJECT_NO and a mention inside a comment do not count.
func hasA2LProject(b []byte) bool {
	for i := 0; i < len(b); {
		switch {
		case b[i] == '/' && i+1 < len(b) && b[i+1] == '*':
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				i++
			}
			if i+1 >= len(b) {
				return false
			}
			i += 2
		case bytes.HasPrefix(b[i:], []byte("/begin")):
			rest := bytes.TrimLeft(b[i+len("/begin"):], " \t\r\n")
			if bytes.HasPrefix(rest, []byte("PROJECT")) && identEnd(rest, len("PROJECT")) {
				return true
			}
			i += len("/begin")
		default:
			i++
		}
	}
	return false
}

func identEnd(b []byte, n int) bool {
	return len(b) == n || b[n] <= ' ' || b[n] == '"' || b[n] == '/'
}

// VerifyResponse is the stamp status of a JSON document: clean, edited, mixed,
// unknown or unstamped overall, and per digest.
type VerifyResponse struct {
	Status  string        `json:"status"`
	Digests []DigestCheck `json:"digests,omitempty"`
}

// DigestCheck is the result for one digest in the stamp.
type DigestCheck struct {
	Canon  string `json:"canon"`
	Digest string `json:"digest"`
	Status string `json:"status"`
}

// String renders the overall status with the per-digest results.
func (v VerifyResponse) String() string {
	if len(v.Digests) == 0 {
		return v.Status
	}
	parts := make([]string, len(v.Digests))
	for i, d := range v.Digests {
		parts[i] = d.Canon + " " + d.Status
	}
	return fmt.Sprintf("%s (%s)", v.Status, strings.Join(parts, ", "))
}

// Verify checks each digest in a JSON or YAML document's stamp.
func Verify(in []byte) (VerifyResponse, error) {
	if Detect(in) == XDF {
		return VerifyResponse{}, errors.New("XDF stamps can't be verified yet")
	}
	in, err := asJSON(in)
	if err != nil {
		return VerifyResponse{}, err
	}
	s, checks, err := canon.Verify(in)
	if err != nil {
		return VerifyResponse{}, err
	}
	v := VerifyResponse{Status: s.String()}
	for _, c := range checks {
		v.Digests = append(v.Digests, DigestCheck{c.Canon, c.Digest.Digest, c.Status.String()})
	}
	return v, nil
}

// LintRequest carries the flash image the KP file describes, and optionally
// the ECU family (me7 or m3) when the image has no Bosch identification.
// Rules, when set, keeps only findings whose rule is in the list.
type LintRequest struct {
	Image  []byte   `json:"image"`
	Family string   `json:"family,omitempty"`
	Rules  []string `json:"rules,omitempty"`
}

// LintResponse lists the findings (docs/autocorrect.md).
type LintResponse struct {
	Family       string         `json:"family"`
	FamilySource string         `json:"familySource"`
	Findings     []lint.Finding `json:"findings"`
	Warnings     []string       `json:"warnings,omitempty"`
}

// Lint checks a KP file (or its model JSON) against its image.
func Lint(in []byte, req LintRequest) (LintResponse, error) {
	f, warnings, err := load(in)
	resp := LintResponse{Warnings: warnings}
	if err != nil {
		return resp, err
	}
	err = resp.lint(f, req)
	return resp, err
}

func (r *LintResponse) lint(f *kp.File, req LintRequest) error {
	if len(req.Image) == 0 {
		return errors.New("no image")
	}
	rep, err := lint.Lint(f, req.Image, lint.Options{Family: req.Family})
	r.Family, r.FamilySource, r.Findings = rep.Family, rep.FamilySource, rep.Findings
	if err != nil || len(req.Rules) == 0 {
		return err
	}
	var out []lint.Finding
	for _, fd := range r.Findings {
		for _, rule := range req.Rules {
			if fd.Rule == rule {
				out = append(out, fd)
				break
			}
		}
	}
	r.Findings = out
	return nil
}

// FixRequest selects the fixes to make. Findings, if given (for example an
// edited lint response), are applied as they are; otherwise the file is
// linted against Image and the findings are chosen by Only (finding IDs), or
// by Rules and MinConfidence (default high). To is the output format
// (default kp).
type FixRequest struct {
	LintRequest
	Rules         []string       `json:"rules,omitempty"`
	Only          []string       `json:"only,omitempty"`
	MinConfidence string         `json:"minConfidence,omitempty"`
	Findings      []lint.Finding `json:"findings,omitempty"`
	To            string         `json:"to,omitempty"`
}

// FixResponse lists the IDs of the applied findings and, when the image was
// given, the findings that remain after the fix.
type FixResponse struct {
	Applied   []string       `json:"applied"`
	Remaining []lint.Finding `json:"remaining,omitempty"`
	Warnings  []string       `json:"warnings,omitempty"`
}

// Fix applies lint fixes to a KP file and re-encodes it. The output is
// parsed back and must match the fixed file.
func Fix(in []byte, req FixRequest) ([]byte, FixResponse, error) {
	f, warnings, err := load(in)
	resp := FixResponse{Applied: []string{}, Warnings: warnings}
	if err != nil {
		return nil, resp, err
	}
	sel := req.Findings
	if sel == nil {
		var lr LintResponse
		if err := lr.lint(f, req.LintRequest); err != nil {
			return nil, resp, err
		}
		min := req.MinConfidence
		if min == "" {
			min = lint.High
		}
		sel = lint.Select(lr.Findings, req.Rules, req.Only, min)
	}
	if err := lint.Apply(f, sel); err != nil {
		return nil, resp, err
	}
	for _, fd := range sel {
		resp.Applied = append(resp.Applied, fd.ID)
	}
	if req.To == "" {
		req.To = KP
	}
	out, err := encode(f, req.To)
	if err != nil {
		return nil, resp, err
	}
	g, _, err := load(out)
	if err != nil {
		return nil, resp, fmt.Errorf("fixed file doesn't parse: %w", err)
	}
	var want, got any = f, g
	if req.To != KP {
		want, got = model.FromKP(f), model.FromKP(g)
	}
	a, aerr := json.Marshal(want)
	b, berr := json.Marshal(got)
	if err := errors.Join(aerr, berr); err != nil {
		return nil, resp, err
	}
	if !bytes.Equal(a, b) {
		return nil, resp, errors.New("fixed file doesn't parse back to the fixed definitions")
	}
	if len(req.Image) > 0 {
		var lr LintResponse
		if err := lr.lint(g, req.LintRequest); err != nil {
			return nil, resp, err
		}
		resp.Remaining = lr.Findings
	}
	return out, resp, nil
}

// VersionResponse is the xdfkit version.
type VersionResponse struct {
	Version string `json:"version"`
}

// errorResponse is Call's response when the method fails.
type errorResponse struct {
	Error string `json:"error"`
}

// Call runs a method by name, with the request as JSON (empty means {}), and
// returns the output bytes and the response as canonical JSON. A failure,
// including a panic, returns no output and {"error": "..."}. Methods: convert
// (ConvertRequest), merge (MergeRequest; the base definition is the input),
// lint (LintRequest), fix (FixRequest), verify and version (no request
// fields). Images, templates and metadata files in requests and responses
// are base64.
func Call(method string, request, input []byte) (out, response []byte) {
	defer func() {
		if r := recover(); r != nil {
			out, response = nil, failure(fmt.Errorf("internal error: %v\n%s", r, debug.Stack()))
		}
	}()
	var resp any
	var err error
	switch method {
	case "convert":
		var req ConvertRequest
		if err = decode(request, &req); err == nil {
			out, resp, err = Convert(input, req)
		}
	case "merge":
		var req MergeRequest
		if err = decode(request, &req); err == nil {
			out, resp, err = Merge(input, req)
		}
	case "verify":
		if err = decode(request, &struct{}{}); err == nil {
			resp, err = Verify(input)
		}
	case "lint":
		var req LintRequest
		if err = decode(request, &req); err == nil {
			resp, err = Lint(input, req)
		}
	case "fix":
		var req FixRequest
		if err = decode(request, &req); err == nil {
			out, resp, err = Fix(input, req)
		}
	case "version":
		if err = decode(request, &struct{}{}); err == nil {
			resp = VersionResponse{Version}
		}
	default:
		err = fmt.Errorf("unknown method %q", method)
	}
	if err != nil {
		return nil, failure(err)
	}
	b, err := canon.Marshal(resp)
	if err != nil {
		return nil, failure(err)
	}
	return out, b
}

func decode(request []byte, v any) error {
	if len(bytes.TrimSpace(request)) == 0 {
		return nil
	}
	if err := canon.Unmarshal(request, v); err != nil {
		return fmt.Errorf("request: %w", err)
	}
	return nil
}

func failure(err error) []byte {
	b, merr := canon.Marshal(errorResponse{err.Error()})
	if merr != nil {
		b, _ = json.Marshal(errorResponse{errors.Join(err, merr).Error()})
	}
	return b
}
