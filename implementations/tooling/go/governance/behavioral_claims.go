package governance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"
)

const (
	behavioralClaimsTool  = "behavioral-relation-claims"
	behavioralCatalogPath = "contracts/concept-authority/behavioral-relations-v1.json"
	behavioralCatalogRule = "behavioral-relation-catalog-invalid"
	behavioralBindingRule = "behavioral-relation-binding-invalid"
)

type behavioralScan struct {
	repo     *repository
	observer *researchObserver
	prose    behavioralProse
}

func checkBehavioralClaims(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	catalog, err := researchText(repo, behavioralCatalogPath)
	if err != nil {
		return behavioralCatalogFailure(repo, behavioralReadError(repo, behavioralCatalogPath, err))
	}
	observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = observer.file.Close() }()
	refusal, err := observer.checkDocument(ctx, researchCatalogOp, []byte(catalog))
	if err != nil {
		return Report{}, err
	}
	if refusal.message != "" {
		return behavioralCatalogFailure(repo, refusal.message)
	}
	scan := behavioralScan{repo: repo, observer: observer, prose: newBehavioralProse()}
	findings, err := scan.findings(ctx)
	if err != nil {
		return Report{}, err
	}
	return researchVerdict(repo, findings)
}

func behavioralCatalogFailure(repo *repository, detail string) (Report, error) {
	return researchVerdict(repo, []Finding{finding(behavioralCatalogRule, "cannot load governed catalog: "+detail, behavioralCatalogPath)})
}

func (scan behavioralScan) findings(ctx context.Context) ([]Finding, error) {
	var findings []Finding
	if scan.repo.file("README.md") {
		readme, err := scan.file(ctx, "README.md")
		if err != nil {
			return nil, err
		}
		findings = append(findings, readme...)
	}
	roots := []string{"docs", "specs", "examples", "contracts/profiles", "contracts/fixtures", "implementations/go"}
	for _, root := range roots {
		part, err := scan.directory(ctx, root)
		if err != nil {
			return nil, err
		}
		findings = append(findings, part...)
	}
	return findings, nil
}

func (scan behavioralScan) directory(ctx context.Context, root string) ([]Finding, error) {
	var findings []Finding
	err := fs.WalkDir(scan.repo.root.FS(), root, func(name string, entry fs.DirEntry, lookupErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if lookupErr == nil && entry.IsDir() && name == "docs/_build" {
			return fs.SkipDir
		}
		if !scan.canReadSurface(name, entry, lookupErr) {
			return nil
		}
		part, err := scan.file(ctx, name)
		findings = append(findings, part...)
		return err
	})
	return findings, err
}

func (scan behavioralScan) canReadSurface(name string, entry fs.DirEntry, lookupErr error) bool {
	return lookupErr == nil && !entry.IsDir() && behavioralClaimSurface(name) && scan.repo.file(name)
}

func behavioralClaimSurface(name string) bool {
	if name == behavioralCatalogPath || strings.HasPrefix(name, "docs/_build/") ||
		strings.HasPrefix(name, "docs/decisions/issue-") && strings.HasSuffix(name, "-preflight.md") ||
		productTestSurface(name) {
		return false
	}
	suffixes := strings.Fields(".json .md .go .toml .yaml .yml")
	return slices.Contains(suffixes, strings.ToLower(filepath.Ext(name)))
}

// productTestSurface identifies test inputs. They contain refused claims by design.
// Published claims in product source, documents and contract fixtures stay in scope.
func productTestSurface(name string) bool {
	return strings.HasPrefix(name, "implementations/go/") &&
		(strings.HasSuffix(name, "_test.go") || strings.Contains(name, "/testdata/"))
}

func (scan behavioralScan) file(ctx context.Context, path string) ([]Finding, error) {
	text, err := researchText(scan.repo, path)
	if err != nil {
		return []Finding{finding(behavioralUnboundRule, "cannot inspect claim surface: "+behavioralReadError(scan.repo, path, err), path)}, nil
	}
	var findings []Finding
	negativeFixture := strings.HasPrefix(path, "contracts/fixtures/") && strings.Contains(path, "/invalid/")
	if strings.EqualFold(filepath.Ext(path), ".json") && !negativeFixture {
		findings, err = scan.bindings(ctx, text, path)
		if err != nil {
			return nil, err
		}
	}
	return append(findings, scan.prose.findings(text, path)...), nil
}

func behavioralReadError(repo *repository, path string, err error) string {
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		message := []rune(errno.Error())
		message[0] = unicode.ToUpper(message[0])
		return fmt.Sprintf("[Errno %d] %s: %s", errno, string(message), pythonRepr(filepath.Join(repo.absolute, path)))
	}
	return err.Error()
}

func (scan behavioralScan) bindings(ctx context.Context, text, path string) ([]Finding, error) {
	var findings []Finding
	for node := range behavioralObjects(text) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !isBehavioralBinding(node) {
			continue
		}
		refusal, err := scan.binding(ctx, node)
		if err != nil {
			return nil, err
		}
		if refusal != "" {
			findings = append(findings, finding(behavioralBindingRule, "behavioral claim binding is invalid: "+refusal, path))
		}
	}
	return findings, nil
}

func behavioralObjects(text string) iter.Seq[*mapping] {
	return func(yield func(*mapping) bool) {
		value, err := decodeJSON([]byte(text), 0, false)
		if err != nil {
			// The reference still scans the prose when JSON admission fails.
			return
		}
		pending := []any{value}
		for len(pending) > 0 {
			index := len(pending) - 1
			value := pending[index]
			pending = pending[:index]
			if node, ok := value.(*mapping); ok && !yield(node) {
				return
			}
			pending = behavioralChildren(pending, value)
		}
	}
}

func behavioralChildren(pending []any, value any) []any {
	switch node := value.(type) {
	case *mapping:
		for _, key := range slices.Backward(node.keys) {
			pending = append(pending, node.get(key))
		}
	case []any:
		for _, child := range slices.Backward(node) {
			pending = append(pending, child)
		}
	}
	return pending
}

func isBehavioralBinding(node *mapping) bool {
	if !node.has("taxonomy_id") || !node.has("taxonomy_revision") || !node.has("relation_id") {
		return false
	}
	schema, _ := node.get("schema_version").(string)
	switch schema {
	case "behavioral-relation-profile/v1", "participant-opacity-analysis-evidence/v1", "participant-opacity-model-check-evidence/v1":
		return false
	default:
		return true
	}
}

func (scan behavioralScan) binding(ctx context.Context, node *mapping) (string, error) {
	data, err := encodeBehavioralJSON(nil, node, 0)
	if err != nil {
		return fmt.Sprintf("binding cannot be encoded as JSON: %v", err), nil
	}
	refusal, err := scan.observer.checkDocument(ctx, researchClaimOp, data)
	if err != nil {
		return "", err
	}
	return refusal.message, nil
}

func encodeBehavioralJSON(dst []byte, value any, depth int) ([]byte, error) {
	if depth > researchEnvelopeDepth {
		return nil, errors.New("binding exceeds the document transport limits")
	}
	switch source := value.(type) {
	case *mapping:
		return encodeBehavioralObject(dst, source, depth)
	case []any:
		return encodeBehavioralArray(dst, source, depth)
	default:
		data, err := json.Marshal(source)
		return append(dst, data...), err
	}
}

func encodeBehavioralObject(dst []byte, source *mapping, depth int) ([]byte, error) {
	dst = append(dst, '{')
	for i, key := range source.keys {
		if i > 0 {
			dst = append(dst, ',')
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		dst = append(dst, name...)
		dst = append(dst, ':')
		dst, err = encodeBehavioralJSON(dst, source.get(key), depth+1)
		if err != nil {
			return nil, err
		}
	}
	return append(dst, '}'), nil
}

func encodeBehavioralArray(dst []byte, source []any, depth int) ([]byte, error) {
	dst = append(dst, '[')
	for i, item := range source {
		if i > 0 {
			dst = append(dst, ',')
		}
		var err error
		dst, err = encodeBehavioralJSON(dst, item, depth+1)
		if err != nil {
			return nil, err
		}
	}
	return append(dst, ']'), nil
}
