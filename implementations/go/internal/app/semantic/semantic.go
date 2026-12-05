// Package semantic builds the result of each raes semantic command for SDL
// sources and portable contracts.
package semantic

import (
	"context"
	"io"
	"log/slog"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/internal/base/logrecord"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// MaxInputBytes bounds every semantic command input.
const MaxInputBytes = 8 << 20

// Status is the stable status class of a command result.
type Status string

// The status classes and their exit statuses.
const (
	Success     Status = "success"
	Invalid     Status = "invalid"
	Usage       Status = "usage"
	Unsupported Status = "unsupported"
	Operational Status = "operational"
	Internal    Status = "internal"
)

// ExitCode returns the documented process exit status.
func (s Status) ExitCode() int {
	switch s {
	case Success:
		return 0
	case Invalid:
		return 1
	case Usage:
		return 2
	case Unsupported:
		return 3
	case Operational:
		return 4
	case Internal:
		return 70
	default:
		return 70
	}
}

// Diagnostic is a value-free finding.
type Diagnostic struct {
	Code     string `json:"code"`
	Domain   string `json:"domain"`
	Address  string `json:"address"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

// Result is the one result shape that every presentation renders.
type Result struct {
	Operation            string            `json:"operation"`
	Status               Status            `json:"status"`
	ContractID           *string           `json:"contract_id"`
	SourceFormat         *string           `json:"source_format"`
	MigrationPolicy      *string           `json:"migration_policy"`
	NormalizationProfile *string           `json:"normalization_profile"`
	ValidationStrength   *string           `json:"validation_strength"`
	ProcessorProfile     *string           `json:"processor_profile"`
	TransformProfile     *string           `json:"transform_profile"`
	Provenance           map[string]string `json:"provenance"`
	Payload              map[string]any    `json:"payload"`
	Diagnostics          []Diagnostic      `json:"diagnostics"`
}

// Command is one bound semantic command. Input is nil when no input is available.
// The adapter checks option syntax; the service checks every semantic choice.
type Command struct {
	Operation, Contract, MigrationPolicy, Transform string
	Input                                           io.Reader
}

// Service holds the immutable owners that the commands use.
type Service struct{ owners *owners }

type owners struct {
	parser    *authoring.Parser
	contracts *admission.Validator
}

var loadOwners = sync.OnceValues(func() (*owners, error) { //nolint:gochecknoglobals // Immutable owners loaded once.
	parser, err := authoring.New(source.DefaultLimits())
	if err != nil {
		return nil, err
	}
	contracts, err := admission.New()
	if err != nil {
		return nil, err
	}
	return &owners{parser: parser, contracts: contracts}, nil
})

// New loads the packaged owners once.
func New() (*Service, error) {
	loaded, err := loadOwners()
	if err != nil {
		return nil, err
	}
	return &Service{owners: loaded}, nil
}

// Run returns the result of one command. It reads at most MaxInputBytes.
// An unknown contract selector fails before the input is read.
func (s *Service) Run(ctx context.Context, command Command) Result {
	_, _, portable := admission.PortableContract(command.Contract)
	if command.Contract != sdl.SourceFormat && !portable {
		result := newResult(command.Operation, "", "")
		return refuse(result, Usage, diagnostic("cli.selector", "cli", "The contract selector is not supported."))
	}
	raw, failure := read(command)
	if failure != nil {
		return refuse(newResult(command.Operation, command.Contract, command.MigrationPolicy), Operational, *failure)
	}
	result, err := s.execute(ctx, command, raw)
	if err != nil {
		// The result reports the internal failure; log the cause once, value-free.
		slog.ErrorContext(ctx, "semantic operation stopped after an unexpected error", slog.String("failure", logrecord.Describe(err)))
		return refuse(newResult(command.Operation, command.Contract, command.MigrationPolicy), Internal, diagnostic("cli.internal", "cli", "The operation failed unexpectedly."))
	}
	return result
}

func (s *Service) execute(ctx context.Context, command Command, raw []byte) (Result, error) {
	if command.Contract == sdl.SourceFormat {
		return s.runSDL(ctx, command, raw)
	}
	return s.runPortable(command, raw)
}

func read(command Command) ([]byte, *Diagnostic) {
	failure := diagnostic("cli.input", "cli", "The input could not be read within the input limit.")
	if command.Input == nil {
		return nil, &failure
	}
	raw, err := io.ReadAll(io.LimitReader(command.Input, MaxInputBytes+1))
	if err != nil || len(raw) > MaxInputBytes {
		return nil, &failure
	}
	return raw, nil
}

func newResult(operation, contract, policy string) Result {
	result := Result{Operation: operation, Status: Success, Provenance: map[string]string{"network": "disabled", "filesystem": "read-only"}, Payload: map[string]any{}, Diagnostics: []Diagnostic{}}
	if contract != "" {
		result.ContractID = new(contract)
	}
	if contract == sdl.SourceFormat {
		result.SourceFormat, result.MigrationPolicy, result.NormalizationProfile = new(sdl.SourceFormat), new(policy), new(canonicalProfile)
	}
	return result
}

func refuse(result Result, status Status, findings ...Diagnostic) Result {
	result.Status = status
	result.Diagnostics = append(result.Diagnostics, findings...)
	return result
}

func diagnostic(code, domain, message string) Diagnostic {
	return Diagnostic{Code: code, Domain: domain, Message: message, Severity: "error"}
}
