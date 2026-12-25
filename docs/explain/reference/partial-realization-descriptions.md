# Partial realization descriptions

A description reports what a producer really knows.
It can name a product family without a release.
It can give more detail for one component than for another.
It never fills in deployment defaults or changes the original request.

Experiment evidence records and realized-form disclosures accept an optional `typed_description`.
Each fact has a semantic pointer, a knowledge state and an optional nested value.
The description also has:

- an observer and a version
- a time and a window
- the achieved basis
- limitations

A single fact can override this provenance.
`known-absent` means that the producer knows that the item is absent.
`not-observed` and `withheld` give no value.
The coverage of a collection names its universe and profile.
It is separate from the author's choice to close the collection.

## Admit a description

The operations are in `implementations/go/contract/admission`.
`admission.ParseRealizationDescription` admits bounded JSON and refuses duplicate members.
A private profile binding keeps its exact coordinates, and its values stay inert.
`Validator.AdmitDomainProfiles` needs an explicit offline context and policy.
The host of the observation runtime supplies both.
Opaque acceptance does not allow a semantic comparison.

## Compare a description

`admission.AssessRealizationDescription` compares a report with the original constraint document and its digest.
A known fact can disprove an exact requirement, even in a partial report.
Whole-object conformance needs complete and compatible coverage.

The exchange keeps observations that conflict. The comparison then reports them.
The comparison never merges observations from different windows silently.
When partial record projections overlap, you must reconcile them explicitly.

## Promote known facts

`admission.PromoteDescription` takes:

- the IDs of the known scalar facts
- the original constraints
- a `DescriptionPromotionDecision`

The decision names the actor, the decision ID, the time and the new target identity and version.
The operation checks composition and refinement.
Then it returns a new document and a transformation record.
It writes no source file and runs nothing.
The original document and the other facts do not change.

## Selection and protection

Observation selectors reach a describer before it gets the detail.
Projection and protection happen before anything is kept.
A selected structured fact can contain an excluded child.
The result then omits the whole fact.

This keeps the exclusion and invents no partial value.
Producers can supply separate leaf facts when a caller needs a finer choice.
Backends own their selection code, and scenario owners own their content.
RAE supplies the shared contracts and the conformance checks.

## Profile data and evidence

The owner address of profile data must stay inside the fact that contains it.
The contract and phase of the owner must match the evidence or run carrier.
The provenance of a nested profile must agree with the basis of the fact.
An observed reference must join the reference that the outer evidence check accepted.

Profile data alone does not verify a reference.
The reporting API checks an evidence-record ID without other coordinates.
Thus a kept claim cannot add another kind, version, digest or path.
The API checks the effective provenance of each kept fact or coverage item.
An overridden default does not become one more evidence claim.

A request for a complete description also needs complete coverage.
That coverage must match the selected scope and profile.
Partial coverage can still be reported when the demand selects it.
