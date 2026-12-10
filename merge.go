package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
)

var versionCounter = regexp.MustCompile(`^((?:[^.]+\.){3,})(\d{2})$`)

// BumpVersion raises the two-digit counter at the end of version by n. The
// counter is the fourth or a later part, so "18.08.58" (no counter) fails.
func BumpVersion(version string, n int) (string, error) {
	m := versionCounter.FindStringSubmatch(version)
	if m == nil {
		return "", fmt.Errorf("version %q does not end in a two-digit counter", version)
	}
	counter, _ := strconv.Atoi(m[2])
	counter += n
	if counter > 99 {
		return "", fmt.Errorf("version %q plus %d patches exceeds the two-digit counter", version, n)
	}
	return fmt.Sprintf("%s%02d", m[1], counter), nil
}

// Merge adds the patches to the base and raises the version by one per
// patch. A patch may only add: any AOID that is already a template, or that
// is already used by another family, is an error. On error, base is left in
// an undefined state.
func Merge(base *Export, patches []*Patch) error {
	version, err := BumpVersion(base.Version, len(patches))
	if err != nil {
		return err
	}

	// Where each template comes from, for error messages.
	templateSource := map[int]string{}
	for aoid := range base.Templates {
		templateSource[aoid] = "the base"
	}
	// Which family each AOID belongs to.
	familyOf := map[int]string{}
	for i, raw := range base.Families {
		var f Family
		if err := json.Unmarshal(raw, &f); err != nil {
			return fmt.Errorf("base: family %d: %w", i+1, err)
		}
		for _, aoid := range f.aoids() {
			if _, ok := familyOf[aoid]; !ok {
				familyOf[aoid] = fmt.Sprintf("family %d of the base", i+1)
			}
		}
	}

	// Templates first, so families may reference templates of any patch.
	for _, p := range patches {
		for _, t := range p.Templates {
			if src, ok := templateSource[t.AOID]; ok {
				return fmt.Errorf("%s: template %d already exists in %s; patches never replace templates", p.File, t.AOID, src)
			}
			raw, err := t.Template.MarshalCompact()
			if err != nil {
				return fmt.Errorf("%s: template %d: %w", p.File, t.AOID, err)
			}
			base.Templates[t.AOID] = raw
			templateSource[t.AOID] = p.File
		}
	}

	for _, p := range patches {
		for i, f := range p.Families {
			name := fmt.Sprintf("family %d of %s", i+1, p.File)
			for _, aoid := range f.aoids() {
				if _, ok := base.Templates[aoid]; !ok {
					return fmt.Errorf("%s: %s: template %d does not exist", p.File, name, aoid)
				}
				if other, ok := familyOf[aoid]; ok {
					return fmt.Errorf("%s: %s: template %d is already in %s", p.File, name, aoid, other)
				}
			}
			for _, aoid := range f.aoids() {
				familyOf[aoid] = name
			}
			base.Families = append(base.Families, f.MarshalCompact())
		}
	}

	// A patch template without ql only becomes an item through a family.
	for _, p := range patches {
		for _, t := range p.Templates {
			if _, ok := familyOf[t.AOID]; !ok && t.Template.QL == nil {
				return fmt.Errorf("%s: template %d has no ql and is in no family, so it would never become an item", p.File, t.AOID)
			}
		}
	}

	base.Version = version
	return nil
}
