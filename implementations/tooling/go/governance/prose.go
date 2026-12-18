package governance

import (
	"encoding/json"
	"path"
	"strings"
)

const proseMarkdownExtension = ".md"

// selectProse reuses the authorities that the retained documentation lane
// uses. Operational bindings are maintained text, not protected history.
func selectProse(r *repository, paths []string) (Report, error) {
	protected, findings, err := protectedProse(r)
	if err != nil || len(findings) > 0 {
		return finish(findings), err
	}
	selected := struct {
		Maintained []string `json:"maintained"`
		Protected  []string `json:"protected"`
	}{Maintained: []string{}, Protected: []string{}}
	seen := map[string]bool{}
	for _, name := range paths {
		if path.Ext(name) != proseMarkdownExtension && path.Ext(name) != ".rst" || seen[name] {
			continue
		}
		seen[name] = true
		if !r.file(name) {
			return Report{}, errUnsafePath
		}
		frozen, readErr := frozenProse(r, name)
		if readErr != nil {
			return Report{}, readErr
		}
		if protected[name] || frozen {
			selected.Protected = append(selected.Protected, name)
		} else {
			selected.Maintained = append(selected.Maintained, name)
		}
	}
	data, err := json.Marshal(selected)
	return Report{Text: string(data)}, err
}

func protectedProse(r *repository) (map[string]bool, []Finding, error) {
	pins, findings := readADRPins(r)
	if len(findings) > 0 {
		return nil, findings, nil
	}
	records, findings := identityRecords(r)
	if len(findings) > 0 {
		return nil, findings, nil
	}
	protected := map[string]bool{"CHANGELOG.md": true, "THIRD_PARTY_NOTICES.md": true}
	for _, pin := range pins {
		if !r.safe(pin.path) {
			return nil, nil, errUnsafePath
		}
		protected[pin.path] = true
	}
	for name, record := range records {
		if record.category != "operational" {
			protected[name] = true
		}
	}
	return protected, nil, nil
}

func frozenProse(r *repository, name string) (bool, error) {
	if path.Base(name) == "requirement.md" && path.Dir(path.Dir(name)) == "docs/requirements" {
		return true, nil
	}
	if path.Dir(name) != adrDirectory || !strings.HasPrefix(path.Base(name), "adr-") {
		return false, nil
	}
	text, err := r.text(name)
	if err != nil {
		return false, err
	}
	status, _ := markdownSection(text, "Status")
	status = strings.ToLower(strings.Join(strings.Fields(status), " "))
	return status == "deprecated" || strings.HasPrefix(status, "superseded by "), nil
}
