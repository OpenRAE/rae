// Package conformance runs the portable conformance checks of the RAES
// contracts: the finite processor suite, the backend fixture suite and the
// registered contract checks. It builds the machine-readable conformance
// report and validates the claim that the report makes.
//
// The checks read supplied or embedded data only. They run no backend, start
// no process and keep no state. A report grants no runtime authority.
package conformance
