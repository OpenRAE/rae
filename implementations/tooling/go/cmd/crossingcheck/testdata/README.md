# Crossing reference inputs

The JSON graph, mutation and catalog inputs come from the unchanged Python implementation at revision `98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429`.
The single-operation files contain the full canonical sidecars.
The two-operation files contain counts and SHA-256 digests of the full edge list and every state or ledger shard.
The tests compare complete results with these inputs.

The four `.mcf` inputs come from the repository capture identified in `witness-fixture-source.json`.
The Go checker evaluates each formula against the current ordered graphs.
These files are test inputs, not evidence of a current native run.
The hosted machine-check job produces fresh results with the pinned checker.
