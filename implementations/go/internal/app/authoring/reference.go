package authoring

import (
	"io/fs"
	"slices"
	"strings"
)

const (
	docsDir     = "docs/explain/sdl/"
	examplesDir = "examples/scenarios/"
	conditions  = "Conditions, propositions, and assertions"
	orchestrate = "Orchestration: injects, events, scripts, stories"
)

// sectionHeadings maps each accepted section name to its sections.md heading.
var sectionHeadings = map[string]string{ //nolint:gochecknoglobals // A fixed table.
	termNodes: "Nodes", termInfrastructure: "Infrastructure", termFeatures: "Features",
	termConditions: conditions, "propositions": conditions, termAssertions: conditions,
	termEntities: "Entities", termInjects: orchestrate, termEvents: orchestrate, termScripts: orchestrate,
	termStories: orchestrate, termOrchestration: orchestrate, termContent: "Content", termAccounts: "Accounts",
	termRelationships: "Relationships", "forwarding_agents": "Forwarding agents", termAgents: "Agents",
	termActionContracts: "Action contracts", termObservationBoundaries: "Observation boundaries",
	termOutcomeInterpretationRules: "Outcome interpretation rules", "behavior_specifications": "Behavior specifications",
	"evidence_requirements": "Evidence requirements", termObjectives: "Objectives", termWorkflows: "Workflows",
	"variables": "Variables",
}

// exampleFiles maps each accepted example alias to its allowlisted file.
var exampleFiles = map[string]string{ //nolint:gochecknoglobals // A fixed allowlist.
	"hospital": termHospitalRansomwareSurgeryDaySDLYAML, "hospital-ransomware": termHospitalRansomwareSurgeryDaySDLYAML, "ransomware": termHospitalRansomwareSurgeryDaySDLYAML,
	"satcom": termSatcomReleasePoisoningSDLYAML, "satellite": termSatcomReleasePoisoningSDLYAML, "supply-chain": termSatcomReleasePoisoningSDLYAML, "release-poisoning": termSatcomReleasePoisoningSDLYAML,
	"port": termPortAuthoritySurgeResponseSDLYAML, "port-authority": termPortAuthoritySurgeResponseSDLYAML, "ot": termPortAuthoritySurgeResponseSDLYAML, "surge": termPortAuthoritySurgeResponseSDLYAML,
}

// Overview returns the language overview.
func (s *Service) Overview() string { return overviewText }

// ParserReference returns the parser reference document.
func (s *Service) ParserReference() (string, error) { return s.document("parser.md"), nil }

// ValidationReference returns the validation reference document.
func (s *Service) ValidationReference() (string, error) { return s.document("validation.md"), nil }

// SectionReference returns the reference text of one section, with its
// matching validation rules.
func (s *Service) SectionReference(section string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(section))
	heading, known := sectionHeadings[key]
	if !known {
		valid := make([]string, 0, len(sectionHeadings))
		for name := range sectionHeadings {
			valid = append(valid, name)
		}
		slices.Sort(valid)
		return "Unknown section '" + section + "'. Valid names: " + strings.Join(valid, ", "), nil
	}
	extracted := extractSection(s.document("sections.md"), heading)
	tag := "verify_" + key
	var rules []string
	for line := range strings.Lines(s.document("validation.md")) {
		line = strings.TrimRight(line, "\r\n")
		if strings.Contains(strings.ReplaceAll(strings.ToLower(line), "-", "_"), tag) {
			rules = append(rules, line)
		}
	}
	if len(rules) > 0 {
		extracted += "\n\n### Validation Rules\n\n" + strings.Join(rules, "\n")
	}
	return extracted, nil
}

// extractSection returns one second-level section of the reference document.
func extractSection(text, heading string) string {
	marker := "## " + heading + "\n"
	start := strings.Index(text, marker)
	if start < 0 {
		return "Section '" + heading + "' not found in reference docs."
	}
	next := strings.Index(text[start+len(marker):], "\n## ")
	if next < 0 {
		return text[start:]
	}
	return strings.TrimRight(text[start:start+len(marker)+next], " \t\n\r\v\f")
}

// Example returns one allowlisted scenario example.
func (s *Service) Example(name string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if file, ok := exampleFiles[key]; ok {
		return s.resource(examplesDir+file, "Example file not found: "+file), nil
	}
	if slices.Contains([]string{termMinimal, "simple", "small", "pentest", "lab"}, key) {
		return minimalExample, nil
	}
	return "Unknown example '" + name + "'. Available: 'hospital', 'satcom', 'port', 'minimal'", nil
}

func (s *Service) document(name string) string {
	return s.resource(docsDir+name, "Documentation file not found: "+name)
}

// resource reads one allowlisted embedded file, or returns the missing text.
func (s *Service) resource(name, missing string) string {
	data, err := fs.ReadFile(s.resources, name)
	if err != nil {
		return missing
	}
	return string(data)
}

// Scaffold returns a starter scenario. Substitution is literal, so braces in
// the name or description are never evaluated.
func (s *Service) Scaffold(complexity, name, description string) string {
	templates := map[string]string{termMinimal: scaffoldMinimal, "standard": scaffoldStandard, "full": scaffoldFull}
	template, ok := templates[strings.ToLower(strings.TrimSpace(complexity))]
	if !ok {
		return "Invalid complexity. Choose: 'minimal', 'standard', or 'full'."
	}
	return strings.ReplaceAll(strings.ReplaceAll(template, "{name}", name), "{desc}", description)
}
