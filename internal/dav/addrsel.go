package dav

import (
	"errors"
	"strings"
)

// addrPropXML is a CARDDAV:prop selector inside an address-data element
// of an address book REPORT request (RFC 6352 10.4.2).
type addrPropXML struct {
	Name    string `xml:"name,attr"`
	Novalue string `xml:"novalue,attr"`
}

// addrSelProp is one parsed property selector: a group prefix (empty
// matches any group) and a property name, both compared case-insensitively.
type addrSelProp struct {
	group   string
	name    string
	novalue bool
}

// addrDataSel is the parsed property selection of an address-data element:
// which vCard properties of the stored card a REPORT should return.
type addrDataSel struct {
	allprop bool
	props   []addrSelProp
}

var (
	// errUnexpectedAddrDataChild marks address-data children outside the
	// RFC 6352 10.4 content model (allprop | prop*).
	errUnexpectedAddrDataChild = errors.New("address-data: unexpected child element")
	// errInvalidAddrDataSel marks a malformed prop selector.
	errInvalidAddrDataSel = errors.New("address-data: invalid prop selector")
)

// newAddrDataSel parses the selectors of an address-data element. An
// element without prop children returns resources in their entirety
// (RFC 6352 10.4), as does allprop.
func newAddrDataSel(allprop *struct{}, props []addrPropXML, extra int) (*addrDataSel, error) {
	if extra > 0 {
		return nil, errUnexpectedAddrDataChild
	}
	if allprop != nil && len(props) > 0 {
		return nil, errInvalidAddrDataSel
	}
	sel := &addrDataSel{allprop: allprop != nil}
	for _, p := range props {
		if p.Name == "" {
			return nil, errInvalidAddrDataSel
		}
		group, name := splitCardGroup(p.Name)
		sp := addrSelProp{group: group, name: strings.ToUpper(name)}
		switch strings.ToLower(p.Novalue) {
		case "", "no":
		case "yes":
			sp.novalue = true
		default:
			return nil, errInvalidAddrDataSel
		}
		sel.props = append(sel.props, sp)
	}
	return sel, nil
}

// cardLineHead splits a vCard content line into its group prefix, property
// name (uppercased) and the head emitted for a novalue selector: the
// property name and parameters up to and including the value-separating
// colon (RFC 6352 10.4.2: "the server will return just the vCard property
// name and any vCard parameters and a trailing ":" without the subsequent
// value data"). Quoted parameter values may contain colons. A line folded
// before its parameters has no separator; the group prefix is still
// stripped and the head is the line plus a colon.
func cardLineHead(line string) (group, name, head string) {
	i := strings.IndexAny(line, ";:")
	namePart := line
	if i >= 0 {
		namePart = line[:i]
	}
	if j := strings.Index(namePart, "."); j > 0 {
		group = namePart[:j]
		namePart = namePart[j+1:]
	}
	name = strings.ToUpper(namePart)
	head = line + ":"
	if i < 0 {
		return group, name, head
	}
	inQuote := false
	for k := i; k < len(line); k++ {
		switch line[k] {
		case '"':
			inQuote = !inQuote
		case ':':
			if !inQuote {
				return group, name, line[:k+1]
			}
		}
	}
	return group, name, head
}

// render narrows stored vCard data to the selected properties. BEGIN:VCARD
// and END:VCARD are always kept; every other content line is kept only
// when a selector matches it, in its original order and form (folded
// continuations included). A selector without a group prefix matches
// properties in any group; a prefixed selector matches exactly that group
// and name (RFC 6352 10.4.2). novalue selectors emit the unfolded property
// head with a trailing colon and no value.
func (s *addrDataSel) render(data []byte) []byte {
	if s == nil || s.allprop || len(s.props) == 0 {
		return data
	}
	// Group the physical lines into logical content lines: a content line
	// plus its folded continuations.
	type logicalLine struct {
		head string
		rest []string
		raw  []string
	}
	var logical []logicalLine
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, "\r")
		if line == "" {
			continue
		}
		if (line[0] == ' ' || line[0] == '\t') && len(logical) > 0 {
			ll := &logical[len(logical)-1]
			ll.rest = append(ll.rest, line)
			ll.raw = append(ll.raw, raw)
			continue
		}
		logical = append(logical, logicalLine{head: line, raw: []string{raw}})
	}
	var out strings.Builder
	for _, ll := range logical {
		upper := strings.ToUpper(ll.head)
		if upper == "BEGIN:VCARD" || upper == "END:VCARD" {
			for _, raw := range ll.raw {
				out.WriteString(raw)
				out.WriteString("\n")
			}
			continue
		}
		group, name, _ := cardLineHead(ll.head)
		matched, novalue := false, false
		for _, sel := range s.props {
			if sel.name != name {
				continue
			}
			if sel.group != "" && !strings.EqualFold(sel.group, group) {
				continue
			}
			matched, novalue = true, sel.novalue
			break
		}
		if !matched {
			continue
		}
		if !novalue {
			for _, raw := range ll.raw {
				out.WriteString(raw)
				out.WriteString("\n")
			}
			continue
		}
		// novalue: unfold the logical line, then cut at the
		// value-separating colon so parameters are preserved.
		full := ll.head
		for _, cont := range ll.rest {
			full += cont[1:]
		}
		_, _, head := cardLineHead(full)
		out.WriteString(head)
		out.WriteString("\r\n")
	}
	return []byte(out.String())
}
