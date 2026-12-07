package profile_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
)

func TestOperatingProfileDeclarations(t *testing.T) {
	tests := []struct {
		id         profile.ID
		boundary   profile.ActorBoundary
		recovery   profile.RecoveryObservationRequirement
		capability profile.Capability
		guarantees int
	}{
		{profile.P0, profile.Embedder, profile.NotApplicable, profile.StoreEphemeral, 5},
		{profile.P1, profile.Embedder, profile.OptionalIndeterminate, profile.StoreOwnerLease, 9},
		{profile.P2, profile.AuthenticatedHTTP, profile.OptionalIndeterminate, profile.HTTPRevisionReads, 13},
	}
	for _, test := range tests {
		t.Run(string(test.id), func(t *testing.T) {
			declaration, err := profile.Select(test.id)
			if err != nil {
				t.Fatal(err)
			}
			if !declaration.Available || !declaration.OneTargetPerStore || !declaration.OneRunPerStore ||
				declaration.ActorBoundary != test.boundary || declaration.RecoveryObservation != test.recovery ||
				len(declaration.Guarantees) != test.guarantees || !slices.Contains(declaration.RequiredCapabilities, test.capability) {
				t.Fatalf("unexpected declaration: %+v", declaration)
			}
			if err := profile.RequireCapabilities(declaration, declaration.RequiredCapabilities); err != nil {
				t.Fatal(err)
			}
			available := slices.DeleteFunc(slices.Clone(declaration.RequiredCapabilities), func(capability profile.Capability) bool {
				return capability == test.capability
			})
			if err := profile.RequireCapabilities(declaration, available); err == nil || !strings.Contains(err.Error(), string(test.capability)) {
				t.Fatalf("missing capability error = %v", err)
			}
		})
	}
}

func TestUnavailableAndUnknownOperatingProfiles(t *testing.T) {
	declaration, err := profile.DeclarationFor(profile.P3)
	if err != nil || declaration.Available || len(declaration.Guarantees) != 0 || declaration.ActorBoundary != profile.Unavailable {
		t.Fatalf("P3 declaration = %+v, %v", declaration, err)
	}
	if _, err = profile.Select(profile.P3); !errors.Is(err, profile.ErrProfileUnavailable) {
		t.Fatalf("P3 selection error = %v", err)
	}
	if _, err = profile.DeclarationFor("future"); err == nil {
		t.Fatal("unknown profile accepted")
	}
}

func TestProfileAndStoreFactsAreImmutable(t *testing.T) {
	first, _ := profile.Select(profile.P2)
	first.Guarantees[0] = profile.Claim{}
	first.Nonclaims[0] = profile.Claim{}
	first.RequiredCapabilities[0] = "changed"
	second, _ := profile.Select(profile.P2)
	if second.Guarantees[0].Identifier == "" || second.Nonclaims[0].Identifier == "" || second.RequiredCapabilities[0] == "changed" {
		t.Fatal("the profile catalog retained a caller change")
	}
	input := []profile.Capability{profile.StoreOwnerLease, profile.StoreOwnerLease, profile.StoreDurable}
	facts, err := profile.NewStoreCapabilities(input)
	if err != nil {
		t.Fatal(err)
	}
	input[0] = "changed"
	returned := facts.Values()
	returned[0] = "changed"
	if got := facts.Values(); !slices.Equal(got, []profile.Capability{profile.StoreDurable, profile.StoreOwnerLease}) {
		t.Fatalf("store capabilities = %v", got)
	}
	for _, invalid := range []profile.Capability{profile.CoreActorContext, profile.HTTPAuthenticatedIdentity, "store.future"} {
		if _, err := profile.NewStoreCapabilities([]profile.Capability{invalid}); err == nil {
			t.Fatalf("store advertised %q", invalid)
		}
	}
}
