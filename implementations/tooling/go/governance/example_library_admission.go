package governance

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

type exampleScenarioInput struct {
	name, entryPath, kind, subject string
	entry                          *mapping
	data                           []byte
	localFiles                     bool
}

func (check *exampleLibraryCheck) scenario(ctx context.Context, input exampleScenarioInput) ([]Finding, error) {
	sources := map[string][]byte{input.entryPath: input.data}
	if input.localFiles {
		if err := check.exampleImports(ctx, input.entryPath, sources); err != nil {
			return nil, err
		}
	}
	result, refusal, err := check.observe(ctx, exampleSDLObserve, exampleSourceInput{Entry: input.entryPath, Sources: sources, Kind: "scenario"})
	if err != nil {
		return nil, err
	}
	if refusal != nil {
		return []Finding{exampleFinding(input.kind+"-body", input.subject+" is not valid SDL: "+refusal.message, input.name)}, nil
	}
	authored, valid := stringList(result.get("authored_fields"), true)
	diagnostics, validDiagnostics := scientificRows(result.get("diagnostics"))
	if result.size() != 3 || object(result.get("document")) == nil || !valid || !validDiagnostics {
		return nil, errors.New("invalid SDL example observation")
	}
	if len(diagnostics) > 0 {
		messages := make([]string, 0, len(diagnostics))
		for _, diagnostic := range diagnostics {
			message := scientificString(diagnostic, "message")
			if diagnostic.size() != 3 || scientificString(diagnostic, "code") == "" || message == "" {
				return nil, errors.New("invalid SDL example advisory")
			}
			messages = append(messages, message)
		}
		return []Finding{exampleFinding(input.kind+"-advisory", input.subject+" produced advisories: "+strings.Join(messages, "; "), input.name)}, nil
	}
	return check.declaredSections(input.entry, authored, input.name), nil
}

func (check *exampleLibraryCheck) declaredSections(entry *mapping, authored []string, name string) []Finding {
	sections, _ := stringList(entry.get("sdl_sections"), true)
	var absent []string
	for _, section := range sections {
		if check.isSection(section) && !slices.Contains(authored, section) {
			absent = append(absent, section)
		}
	}
	if len(absent) == 0 {
		return nil
	}
	slices.Sort(absent)
	message := "sdl_sections of entry " + pythonRepr(entry.get("id")) + " lists sections absent from the validated SDL: " + pythonRepr(slices.Compact(absent))
	return []Finding{exampleFinding(exampleEntrySectionsRule, message, name)}
}

func (check *exampleLibraryCheck) exampleImports(ctx context.Context, entry string, sources map[string][]byte) error {
	const maxFiles, maxSourceBytes, maxTotalBytes = 257, 8 << 20, 32 << 20
	pending := []string{entry}
	size := len(sources[entry])
	for index := 0; index < len(pending); index++ {
		current := pending[index]
		refs, err := check.exampleImportReferences(ctx, current, sources[current])
		if err != nil {
			return err
		}
		for _, ref := range refs {
			filename := exampleLocalImport(current, ref)
			if filename == "" || sources[filename] != nil || len(sources) >= maxFiles || size >= maxTotalBytes {
				continue
			}
			resolved, present := researchRegularPath(check.repo, filename)
			if !present {
				continue
			}
			input, err := researchBytesWithin(check.repo, resolved, int64(min(maxSourceBytes, maxTotalBytes-size)))
			if err == nil {
				sources[filename] = input
				pending = append(pending, filename)
				size += len(input)
			}
		}
	}
	return nil
}

func (check *exampleLibraryCheck) exampleImportReferences(ctx context.Context, entry string, data []byte) ([]*mapping, error) {
	result, refusal, err := check.observe(ctx, exampleSDLObserve, exampleSourceInput{
		Entry: entry, Sources: map[string][]byte{entry: data}, Kind: "fragment",
	})
	if err != nil || refusal != nil {
		return nil, err
	}
	if result.size() != 3 || !result.has("document") {
		return nil, errors.New("invalid SDL source fragment observation")
	}
	imports, _ := scientificRows(object(result.get("document")).get("imports"))
	return imports, nil
}

func exampleLocalImport(current string, row *mapping) string {
	source := scientificString(row, "source")
	var relative string
	switch {
	case source == "":
		relative = scientificString(row, researchPathField)
	case strings.HasPrefix(source, "local:"):
		relative = strings.TrimPrefix(source, "local:")
	}
	if relative == "" || path.IsAbs(relative) || slices.Contains(strings.Split(relative, "/"), "..") {
		return ""
	}
	return path.Join(path.Dir(current), relative)
}

func (check *exampleLibraryCheck) experiment(ctx context.Context, name string, data []byte) (Finding, error) {
	entry := path.Base(name)
	result, refusal, err := check.observe(ctx, exampleExperimentObserve, exampleSourceInput{Entry: entry, Sources: map[string][]byte{entry: data}})
	if err != nil {
		return Finding{}, err
	}
	if refusal != nil {
		message := "template body is not a valid " + exampleExperiment + " document: " + refusal.message
		return exampleFinding("template-body", message, name), nil
	}
	if result.size() != 1 || object(result.get("document")) == nil {
		return Finding{}, errors.New("invalid experiment example observation")
	}
	return Finding{}, nil
}

func escapeExampleSDLScalars(data []byte) []byte {
	var text strings.Builder
	text.Grow(len(data))
	for _, character := range string(data) {
		if character >= 0x7f && character <= 0x9f || character == '\ufffe' || character == '\uffff' || character == '\ufeff' {
			_, _ = fmt.Fprintf(&text, "\\u%04x", character)
		} else {
			text.WriteRune(character)
		}
	}
	return []byte(text.String())
}
