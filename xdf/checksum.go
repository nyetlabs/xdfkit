package xdf

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"

	"go.nyet.org/xdfkit/model"
)

// guidRE matches a bare lowercase GUID.
var guidRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// checksumElem is one XDFCHECKSUM. The reader uses checksumRegion on its own.
type checksumElem struct {
	XMLName  xml.Name       `xml:"XDFCHECKSUM"`
	UniqueID string         `xml:"uniqueid,attr"`
	Title    string         `xml:"title"`
	Region   checksumRegion `xml:"REGION"`
}

// checksumRegion is the REGION of an XDFCHECKSUM. The reader uses the plug-in
// id and the calculationmethod; the writer also fills the range and store.
type checksumRegion struct {
	PluginModuleID    string `xml:"pluginmoduleid"`
	DataStart         string `xml:"datastart"`
	DataEnd           string `xml:"dataend"`
	StoreAddress      string `xml:"storeaddress"`
	CalculationMethod string `xml:"calculationmethod"`
}

// checksumElement is one XDFCHECKSUM. id is its uniqueid. The module must be
// a GUID, braced or bare, any case. A negative index fails the write.
func checksumElement(c *model.Checksum, id int) (*checksumElem, error) {
	if c.Index < 0 {
		return nil, fmt.Errorf("checksum index %d is negative", c.Index)
	}
	bare, ok := bareModule(c.Module)
	if !ok {
		return nil, fmt.Errorf("checksum module %q is not a GUID", c.Module)
	}
	return &checksumElem{
		UniqueID: hex(id), Title: c.Slot,
		Region: checksumRegion{
			PluginModuleID: bare, DataStart: "0x0", DataEnd: "0x0", StoreAddress: "0x0",
			CalculationMethod: hex(c.Index),
		},
	}, nil
}

// checksumFrom copies an XDFCHECKSUM into the model. The string is a warning
// and the bool is false when the module is not a GUID or the
// calculationmethod is not hex.
func checksumFrom(r *robject) (*model.Checksum, string, bool) {
	name := csumName(r)
	raw, method := "", ""
	if r.Region != nil {
		raw, method = r.Region.PluginModuleID, r.Region.CalculationMethod
	}
	bare, ok := bareModule(raw)
	if !ok {
		return nil, fmt.Sprintf("%s: module %q is not a GUID", name, strings.TrimSpace(raw)), false
	}
	n, err := parseHex(method)
	if err != nil {
		return nil, fmt.Sprintf("%s: calculationmethod %q is not hex", name, strings.TrimSpace(method)), false
	}
	return &model.Checksum{Module: "{" + bare + "}", Slot: strings.TrimSpace(r.Title), Index: int(n)}, "", true
}

func csumName(r *robject) string {
	if id := strings.TrimSpace(r.UniqueID); id != "" {
		return "XDFCHECKSUM " + id
	}
	return "XDFCHECKSUM"
}

// bareModule returns a GUID without braces, lowercase. s may be braced or
// bare, in any case.
func bareModule(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "{"); ok {
		s, ok = strings.CutSuffix(rest, "}")
		if !ok {
			return "", false
		}
		s = strings.TrimSpace(s)
	} else if strings.Contains(s, "}") {
		return "", false
	}
	s = strings.ToLower(s)
	return s, guidRE.MatchString(s)
}
