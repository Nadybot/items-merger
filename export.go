package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// MinQL and MaxQL bound the QLs of family steps and of patch templates.
const (
	MinQL = 1
	MaxQL = 500
)

// Export is an item data export. Base templates and families are kept as
// compact raw JSON, so merging does not change a single byte of them.
type Export struct {
	Version   string
	Templates map[int]json.RawMessage
	Families  []json.RawMessage
}

// Family is one family of an export or a patch.
type Family struct {
	Name  *string     `json:"name,omitempty"`
	Items [][][]int64 `json:"items"`
}

// Template is one template of a patch. It is decoded strictly and written
// in the key order of the export.
type Template struct {
	QL            *int64                     `json:"ql"`
	Name          string                     `json:"name"`
	Types         []string                   `json:"types"`
	Buffs         map[string]json.RawMessage `json:"buffs"`
	Stats         map[string]int64           `json:"stats"`
	FroobFriendly *bool                      `json:"froob_friendly"`
}

// Patch is one patch file: templates and/or families to add to the base.
type Patch struct {
	File      string
	Templates []PatchTemplate
	Families  []Family
}

// PatchTemplate is a template of a patch with its AOID.
type PatchTemplate struct {
	AOID     int
	Template Template
}

// rawMember is one member of a JSON object, in document order.
type rawMember struct {
	Key   string
	Value json.RawMessage
}

// decodeObject decodes a JSON object into its members in document order and
// fails on duplicate keys, which encoding/json would silently overwrite.
func decodeObject(data []byte) ([]rawMember, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("expected an object")
	}
	var members []rawMember
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key := tok.(string)
		if seen[key] {
			return nil, fmt.Errorf("duplicate key %q", key)
		}
		seen[key] = true
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("%q: %w", key, err)
		}
		members = append(members, rawMember{key, value})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("data after the end of the object")
	}
	return members, nil
}

// parseAOID parses an AOID key: a positive decimal number without leading
// zeros.
func parseAOID(key string) (int, error) {
	aoid, err := strconv.Atoi(key)
	if err != nil || aoid <= 0 || strconv.Itoa(aoid) != key {
		return 0, fmt.Errorf("invalid AOID %q", key)
	}
	return aoid, nil
}

func compact(raw json.RawMessage) (json.RawMessage, error) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// LoadExport reads an export.
func LoadExport(file string) (*Export, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	members, err := decodeObject(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	exp := &Export{Templates: map[int]json.RawMessage{}}
	var haveVersion, haveTemplates bool
	for _, m := range members {
		switch m.Key {
		case "version":
			if err := json.Unmarshal(m.Value, &exp.Version); err != nil || exp.Version == "" {
				return nil, fmt.Errorf("%s: version is not a non-empty string", file)
			}
			haveVersion = true
		case "templates":
			templates, err := decodeObject(m.Value)
			if err != nil {
				return nil, fmt.Errorf("%s: templates: %w", file, err)
			}
			for _, t := range templates {
				aoid, err := parseAOID(t.Key)
				if err != nil {
					return nil, fmt.Errorf("%s: templates: %w", file, err)
				}
				if exp.Templates[aoid], err = compact(t.Value); err != nil {
					return nil, fmt.Errorf("%s: template %d: %w", file, aoid, err)
				}
			}
			haveTemplates = true
		case "families":
			var families []json.RawMessage
			if err := json.Unmarshal(m.Value, &families); err != nil {
				return nil, fmt.Errorf("%s: families: %w", file, err)
			}
			for i, f := range families {
				c, err := compact(f)
				if err != nil {
					return nil, fmt.Errorf("%s: family %d: %w", file, i+1, err)
				}
				exp.Families = append(exp.Families, c)
			}
		}
	}
	if !haveVersion || !haveTemplates {
		return nil, fmt.Errorf("%s: version or templates missing", file)
	}
	return exp, nil
}

// checkKeys fails on keys of a JSON object that are not exactly one of
// allowed. encoding/json matches field names case-insensitively, so this
// catches "Name" or "qL" that DisallowUnknownFields lets through.
func checkKeys(data []byte, allowed ...string) error {
	members, err := decodeObject(data)
	if err != nil {
		return err
	}
	for _, m := range members {
		ok := false
		for _, a := range allowed {
			ok = ok || m.Key == a
		}
		if !ok {
			return fmt.Errorf("unknown field %q", m.Key)
		}
	}
	return nil
}

func strictUnmarshal(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("data after the end of the document")
	}
	return nil
}

// LoadPatch reads and checks a patch file on its own. Checks against the
// base and other patches are done by Merge.
func LoadPatch(file string) (*Patch, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	members, err := decodeObject(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	p := &Patch{File: file}
	for _, m := range members {
		switch m.Key {
		case "templates":
			templates, err := decodeObject(m.Value)
			if err != nil {
				return nil, fmt.Errorf("%s: templates: %w", file, err)
			}
			for _, t := range templates {
				aoid, err := parseAOID(t.Key)
				if err != nil {
					return nil, fmt.Errorf("%s: templates: %w", file, err)
				}
				var tpl Template
				if err := checkKeys(t.Value, "ql", "name", "types", "buffs", "stats", "froob_friendly"); err != nil {
					return nil, fmt.Errorf("%s: template %d: %w", file, aoid, err)
				}
				if err := strictUnmarshal(t.Value, &tpl); err != nil {
					return nil, fmt.Errorf("%s: template %d: %w", file, aoid, err)
				}
				if err := tpl.check(); err != nil {
					return nil, fmt.Errorf("%s: template %d: %w", file, aoid, err)
				}
				p.Templates = append(p.Templates, PatchTemplate{aoid, tpl})
			}
		case "families":
			var raws []json.RawMessage
			if err := json.Unmarshal(m.Value, &raws); err != nil {
				return nil, fmt.Errorf("%s: families: %w", file, err)
			}
			for i, raw := range raws {
				if err := checkKeys(raw, "name", "items"); err != nil {
					return nil, fmt.Errorf("%s: family %d: %w", file, i+1, err)
				}
			}
			if err := strictUnmarshal(m.Value, &p.Families); err != nil {
				return nil, fmt.Errorf("%s: families: %w", file, err)
			}
			for i, f := range p.Families {
				if err := f.check(); err != nil {
					return nil, fmt.Errorf("%s: family %d: %w", file, i+1, err)
				}
			}
		default:
			return nil, fmt.Errorf("%s: unknown key %q (a patch has only templates and families)", file, m.Key)
		}
	}
	if len(p.Templates) == 0 && len(p.Families) == 0 {
		return nil, fmt.Errorf("%s: the patch adds nothing", file)
	}
	return p, nil
}

func (t *Template) check() error {
	if strings.TrimSpace(t.Name) == "" {
		return errors.New("name missing or empty")
	}
	if t.QL != nil && (*t.QL < MinQL || *t.QL > MaxQL) {
		return fmt.Errorf("ql %d outside %d..%d", *t.QL, MinQL, MaxQL)
	}
	for _, typ := range t.Types {
		if typ == "" {
			return errors.New("empty type")
		}
	}
	for id := range t.Stats {
		if _, err := parseStatID(id); err != nil {
			return fmt.Errorf("stats: %w", err)
		}
	}
	for id, raw := range t.Buffs {
		if _, err := parseStatID(id); err != nil {
			return fmt.Errorf("buffs: %w", err)
		}
		var single int64
		var list []int64
		if json.Unmarshal(raw, &single) != nil && (json.Unmarshal(raw, &list) != nil || len(list) == 0) {
			return fmt.Errorf("buffs: %s: not an integer or a non-empty list of integers", id)
		}
	}
	return nil
}

func parseStatID(key string) (int, error) {
	id, err := strconv.Atoi(key)
	if err != nil || id < 0 || strconv.Itoa(id) != key {
		return 0, fmt.Errorf("invalid ID %q", key)
	}
	return id, nil
}

func (f *Family) check() error {
	if f.Name != nil && strings.TrimSpace(*f.Name) == "" {
		return errors.New("empty name")
	}
	if len(f.Items) == 0 {
		return errors.New("no items")
	}
	for i, item := range f.Items {
		if len(item) != 1 && len(item) != 2 {
			return fmt.Errorf("item %d: %d steps instead of 1 or 2", i+1, len(item))
		}
		for _, step := range item {
			if len(step) != 2 {
				return fmt.Errorf("item %d: a step is not [aoid, ql]", i+1)
			}
			if step[0] <= 0 {
				return fmt.Errorf("item %d: invalid AOID %d", i+1, step[0])
			}
			if step[1] < MinQL || step[1] > MaxQL {
				return fmt.Errorf("item %d: QL %d outside %d..%d", i+1, step[1], MinQL, MaxQL)
			}
		}
		if len(item) == 2 && item[0][1] > item[1][1] {
			return fmt.Errorf("item %d: low QL %d above high QL %d", i+1, item[0][1], item[1][1])
		}
	}
	return nil
}

// aoids returns the distinct AOIDs a family references.
func (f *Family) aoids() []int {
	seen := map[int]bool{}
	var result []int
	for _, item := range f.Items {
		for _, step := range item {
			if len(step) > 0 && !seen[int(step[0])] {
				seen[int(step[0])] = true
				result = append(result, int(step[0]))
			}
		}
	}
	return result
}

// sortedNumericKeys returns the keys of a map with numeric string keys in
// numeric order.
func sortedNumericKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, _ := strconv.Atoi(keys[i])
		b, _ := strconv.Atoi(keys[j])
		return a < b
	})
	return keys
}

func marshalString(s string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// MarshalCompact writes a template in the layout of the export: keys in the
// order ql, name, types, buffs, stats, froob_friendly, IDs in numeric order.
func (t *Template) MarshalCompact() (json.RawMessage, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	sep := ""
	field := func(key string) {
		b.WriteString(sep)
		b.WriteString(`"` + key + `":`)
		sep = ","
	}
	if t.QL != nil {
		field("ql")
		b.WriteString(strconv.FormatInt(*t.QL, 10))
	}
	field("name")
	b.Write(marshalString(t.Name))
	if len(t.Types) > 0 {
		field("types")
		b.WriteByte('[')
		for i, typ := range t.Types {
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(marshalString(typ))
		}
		b.WriteByte(']')
	}
	if len(t.Buffs) > 0 {
		field("buffs")
		b.WriteByte('{')
		for i, id := range sortedNumericKeys(t.Buffs) {
			if i > 0 {
				b.WriteByte(',')
			}
			v, err := compact(t.Buffs[id])
			if err != nil {
				return nil, err
			}
			b.WriteString(`"` + id + `":`)
			b.Write(v)
		}
		b.WriteByte('}')
	}
	field("stats")
	b.WriteByte('{')
	for i, id := range sortedNumericKeys(t.Stats) {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`"` + id + `":` + strconv.FormatInt(t.Stats[id], 10))
	}
	b.WriteByte('}')
	if t.FroobFriendly != nil {
		field("froob_friendly")
		b.WriteString(strconv.FormatBool(*t.FroobFriendly))
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// MarshalCompact writes a family in the layout of the export.
func (f *Family) MarshalCompact() json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	if f.Name != nil {
		b.WriteString(`"name":`)
		b.Write(marshalString(*f.Name))
		b.WriteByte(',')
	}
	b.WriteString(`"items":[`)
	for i, item := range f.Items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('[')
		for j, step := range item {
			if j > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "[%d,%d]", step[0], step[1])
		}
		b.WriteByte(']')
	}
	b.WriteString("]}")
	return b.Bytes()
}

// WriteCompact writes the export in the published layout: one family or one
// template per line, templates in numeric AOID order.
func (e *Export) WriteCompact(w io.Writer) error {
	var b bytes.Buffer
	b.WriteString(`{"version":`)
	b.Write(marshalString(e.Version))
	b.WriteString(",\n\"families\":[")
	for i, f := range e.Families {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
		b.Write(f)
	}
	if len(e.Families) > 0 {
		b.WriteByte('\n')
	}
	b.WriteString("],\n\"templates\":{")
	aoids := make([]int, 0, len(e.Templates))
	for aoid := range e.Templates {
		aoids = append(aoids, aoid)
	}
	sort.Ints(aoids)
	for i, aoid := range aoids {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "\n\"%d\":", aoid)
		b.Write(e.Templates[aoid])
	}
	if len(aoids) > 0 {
		b.WriteByte('\n')
	}
	b.WriteString("}}\n")
	_, err := w.Write(b.Bytes())
	return err
}
