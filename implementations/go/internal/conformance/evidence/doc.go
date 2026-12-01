// Package evidence compares finite, run-bound conformance evidence: bounded
// but-for necessity, repeatability consistency and behavioral probes.
//
// One implementation admits the shared parts of each comparison: text and
// digest fields, the producer and validator binding, the claim, and the
// evidence that resolves through an admitted run. Only this package can
// assemble comparison evidence, so a caller cannot forge it from values.
package evidence
