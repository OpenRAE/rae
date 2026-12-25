# Mixed-control SDL fixture corpus

This reference describes portable ACT-617 mixed-control authoring evidence.

- `valid/` documents must pass strict source decoding and semantic validation.
- `invalid/` documents must pass strict source decoding but fail mixed-control
  semantic validation for the boundary named by the fixture.

These fixtures complement the presentation-only `sdl-yaml-v1` corpus, whose
invalid documents fail before semantic validation.

The [mixed-control reference](../../../../specs/formal/participant-semantics/reusable-mixed-control.md)
gives the exact policy and occurrence rules.
`implementations/go/internal/sdl/authoring/instantiate_test.go`
checks this corpus.
Fixture acceptance does not establish native runtime execution.
