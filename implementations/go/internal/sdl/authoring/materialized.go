package authoring

import (
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const semanticRefusalCode = "sdl-semantic-invalid"

func semanticInvalid() error { return fault.New(fault.InvalidInput, semanticRefusalCode, nil) }

// The reference always checks materialized semantics, including during format.
// Authored formatting deliberately stops at construction and import checks.
func (p *Parser) checkFormatPhase(document *Document) error {
	if document.contract != materializedContract {
		return nil
	}
	err := p.checkMaterializedFormat(document)
	if category, known := fault.CategoryOf(err); known && category == fault.InvalidInput {
		return fault.New(fault.InvalidInput, semanticRefusalCode, err)
	}
	return err
}
func (p *Parser) checkMaterializedFormat(document *Document) error {
	model, err := p.newSemanticModel(document)
	if err != nil {
		return err
	}
	collector := newSemanticCollector(document)
	if err := model.check(&collector); err != nil {
		return err
	}
	if len(collector.errors) != 0 {
		return &semanticError{findings: collector.errors}
	}
	return nil
}

// Materialized reports whether the document is a materialized scenario. The
// reference checks materialized semantics even when a caller skips semantic
// validation.
func (d *Document) Materialized() bool { return d.contract == materializedContract }

// materializedDefaults gives the compiled view its constructor defaults. The
// document keeps only the supplied fields, which its identity commits to.
func (p *Parser) materializedDefaults(document *Document) ([]byte, error) {
	data := document.modelBytes()
	parsed, err := ingress.Parse(data, modelLimits(data), ingress.Object)
	if err != nil {
		return nil, err
	}
	work := compositionJSONWork(p.limits)
	fill := importDefaultWalk{queries: newScopeQueries(p, materializedContract, object(parsed)), remaining: work}
	full, err := fill.value(parsed, p.schemas[materializedContract], "#")
	if err != nil {
		return nil, err
	}
	order, err := semanticOrder(data)
	if err != nil {
		return nil, err
	}
	return encode(instantiationOrder(full, "", order), work, false)
}
