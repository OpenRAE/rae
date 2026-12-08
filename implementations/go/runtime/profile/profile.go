// Package profile declares the operating profiles and store facts of ADR-104.
package profile

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ID identifies an operating profile in ADR-104.
type ID string

// These identifiers are the complete operating profile catalog.
const (
	P0 ID = "P0"
	P1 ID = "P1"
	P2 ID = "P2"
	P3 ID = "P3"
)

// ActorBoundary identifies the authority that supplies caller identity.
type ActorBoundary string

// RecoveryObservationRequirement describes how a profile handles interrupted effects.
type RecoveryObservationRequirement string

// Capability identifies a fact that a component must establish for a profile.
type Capability string

// Claim names one guarantee or nonclaim of a profile.
type Claim struct{ Identifier, Description string }

// Declaration describes a profile and the capabilities it requires.
type Declaration struct {
	Profile                           ID
	Label                             string
	Guarantees, Nonclaims             []Claim
	OneTargetPerStore, OneRunPerStore bool
	ActorBoundary                     ActorBoundary
	RecoveryObservation               RecoveryObservationRequirement
	RequiredCapabilities              []Capability
	Available                         bool
}

// StoreCapabilities retains the admitted capability facts of a store.
type StoreCapabilities struct{ capabilities []Capability }

// These values identify component capabilities, actor boundaries and recovery requirements.
const (
	StoreEphemeral            Capability                     = "store.ephemeral"
	StoreDurable              Capability                     = "store.durable"
	StoreAtomicClaims         Capability                     = "store.atomic-claims"
	StoreAtomicTerminal       Capability                     = "store.atomic-terminal"
	StoreRevisionCAS          Capability                     = "store.revision-cas"
	StoreAudit                Capability                     = "store.audit"
	StoreScopeBound           Capability                     = "store.scope-bound"
	StoreOwnerLease           Capability                     = "store.owner-lease"
	CoreActorContext          Capability                     = "core.actor-context"
	CoreMutationAuthority     Capability                     = "core.mutation-authority"
	CoreStartupReconciliation Capability                     = "core.startup-reconciliation"
	HTTPAuthenticatedIdentity Capability                     = "http.authenticated-identity"
	HTTPSingleWorker          Capability                     = "http.single-worker"
	HTTPBoundedAdmission      Capability                     = "http.bounded-admission"
	HTTPRevisionReads         Capability                     = "http.revision-reads"
	Embedder                  ActorBoundary                  = "embedder"
	AuthenticatedHTTP         ActorBoundary                  = "authenticated-http"
	Unavailable               ActorBoundary                  = "unavailable"
	NotApplicable             RecoveryObservationRequirement = "not-applicable"
	OptionalIndeterminate     RecoveryObservationRequirement = "optional-indeterminate"
	FutureUnspecified         RecoveryObservationRequirement = "future-unspecified"
)

// ErrProfileUnavailable reports selection of the unavailable coordinated profile.
var ErrProfileUnavailable = errors.New("control-plane profile P3 is unavailable")

// NewStoreCapabilities admits only the closed set of store-owned facts.
func NewStoreCapabilities(capabilities []Capability) (StoreCapabilities, error) {
	available := make(map[Capability]bool, 8)
	for _, capability := range capabilities {
		if !slices.Contains([]Capability{
			StoreEphemeral, StoreDurable, StoreAtomicClaims, StoreAtomicTerminal,
			StoreRevisionCAS, StoreAudit, StoreScopeBound, StoreOwnerLease,
		}, capability) {
			return StoreCapabilities{}, errors.New("store capabilities must use closed store capability identifiers")
		}
		available[capability] = true
	}
	values := make([]Capability, 0, len(available))
	for capability := range available {
		values = append(values, capability)
	}
	slices.Sort(values)
	return StoreCapabilities{capabilities: values}, nil
}

// Values returns an independent copy of the admitted store facts.
func (s StoreCapabilities) Values() []Capability { return slices.Clone(s.capabilities) }

// CoreCapabilities gives the facts provided by a conforming runtime core.
func CoreCapabilities() []Capability {
	return []Capability{CoreActorContext, CoreMutationAuthority, CoreStartupReconciliation}
}

// DeclarationFor returns an independent declaration for the selected profile.
func DeclarationFor(id ID) (Declaration, error) {
	switch id {
	case P0:
		return ephemeralDeclaration(), nil
	case P1:
		return durableDeclaration(), nil
	case P2:
		return servedDeclaration(), nil
	case P3:
		return coordinatedDeclaration(), nil
	default:
		return Declaration{}, errors.New("control-plane profile must use a closed profile identifier")
	}
}

// Select admits a profile that has an available reference composition.
func Select(id ID) (Declaration, error) {
	declaration, err := DeclarationFor(id)
	if err != nil {
		return Declaration{}, err
	}
	if !declaration.Available {
		return Declaration{}, ErrProfileUnavailable
	}
	return declaration, nil
}

// RequireCapabilities checks the canonical requirements for the selected profile.
func RequireCapabilities(declaration Declaration, available []Capability) error {
	canonical, err := Select(declaration.Profile)
	if err != nil {
		return err
	}
	missing := []string{}
	for _, capability := range canonical.RequiredCapabilities {
		if !slices.Contains(available, capability) {
			missing = append(missing, string(capability))
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("control-plane profile %s missing capabilities: %s", canonical.Profile, strings.Join(missing, ", "))
	}
	return nil
}

func baseDeclaration(id ID, label string) Declaration {
	return Declaration{
		Profile: id, Label: label,
		Available: true, OneTargetPerStore: true, OneRunPerStore: true,
		ActorBoundary: Embedder,
		Guarantees: []Claim{
			{"in-process-safety", "One process owns runtime mutation and validation."},
			{"actor-scoped-idempotency", "Claims and receipts bind to the actor and scope."},
			{"target-run-isolation", "One target and one run occupy a store."},
			{"revision-cas", "Snapshot writes compare the observed revision."},
			{"atomic-audit", "Terminal state and operational audit commit together."},
		},
		Nonclaims: []Claim{
			{"multi-owner", "No concurrent process ownership is promised."},
			{"high-availability", "No availability topology is promised."},
			{"exactly-once-effects", "External backend effects are not exactly once."},
			{"multitenancy", "One store does not multiplex tenants."},
		},
		RequiredCapabilities: []Capability{
			StoreAtomicClaims, StoreAtomicTerminal, StoreRevisionCAS, StoreAudit, StoreScopeBound,
			CoreActorContext, CoreMutationAuthority,
		},
	}
}

func ephemeralDeclaration() Declaration {
	out := baseDeclaration(P0, "ephemeral")
	out.RecoveryObservation = NotApplicable
	out.RequiredCapabilities = append(out.RequiredCapabilities, StoreEphemeral)
	out.Nonclaims = slices.Insert(out.Nonclaims, 0,
		Claim{"durability", "Process loss loses the run."},
		Claim{"restart-recovery", "No process-loss recovery is promised."},
	)
	slices.Sort(out.RequiredCapabilities)
	return out
}

func durableDeclaration() Declaration {
	out := baseDeclaration(P1, "local durable")
	out.RecoveryObservation = OptionalIndeterminate
	out.RequiredCapabilities = append(out.RequiredCapabilities, StoreDurable, StoreOwnerLease, CoreStartupReconciliation)
	out.Guarantees = append(out.Guarantees,
		Claim{"durable-state", "Authoritative state survives process loss."},
		Claim{"retained-idempotency", "Durable claims prevent automatic effect replay."},
		Claim{"lease-admission", "One process-bound owner is admitted."},
		Claim{"startup-reconciliation", "Interrupted work is classified without replay."},
	)
	slices.Sort(out.RequiredCapabilities)
	return out
}

func servedDeclaration() Declaration {
	out := durableDeclaration()
	out.Profile, out.Label, out.ActorBoundary = P2, "served", AuthenticatedHTTP
	out.RequiredCapabilities = append(out.RequiredCapabilities,
		HTTPAuthenticatedIdentity, HTTPSingleWorker, HTTPBoundedAdmission, HTTPRevisionReads,
	)
	out.Guarantees = append(out.Guarantees,
		Claim{"authenticated-transport", "The adapter authenticates its callers."},
		Claim{"actor-bound-disclosure", "Reads bind to the authenticated actor."},
		Claim{"owner-serialized-mutation", "One service owner serializes mutations."},
		Claim{"revision-carrying-reads", "Reads identify the observed snapshot revision."},
	)
	out.Nonclaims = slices.Insert(out.Nonclaims, 1,
		Claim{"multi-worker", "The adapter does not coordinate multiple workers."},
		Claim{"tls-proxy-deployment", "TLS and proxy topology belong to deployment."},
	)
	slices.Sort(out.RequiredCapabilities)
	return out
}

func coordinatedDeclaration() Declaration {
	return Declaration{
		Profile: P3, Label: "coordinated (future)",
		ActorBoundary: Unavailable, RecoveryObservation: FutureUnspecified,
		Nonclaims: []Claim{
			{"future-coordination", "Coordination, fencing, scheduling, cache coherence, and tenant isolation require a future decision."},
		},
	}
}
