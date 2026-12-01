// Package runtimestate checks runtime-state documents: workflow, evaluation
// and participant-episode results, their history events, and the
// cross-record rules of a runtime snapshot.
//
// The checks take documents that passed their contract schema gate. They
// return ordered diagnostics with codes and addresses. They read no file,
// call no backend and keep no state.
package runtimestate
