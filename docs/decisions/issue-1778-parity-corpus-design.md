# Golden parity corpus

Issue #1778 records the machine-readable behavior of the Python implementation as a golden corpus.
The Go port compares each component with that record.
The corpus stays as a regression suite until #1872.

Only machine-readable behavior is parity data.
Help text and free-text messages can change.
The expected results come from the Python implementation, not from a hand-written list.

## Corpus

The harness and its data are in `implementations/tooling/go/internal/verification/testdata/parity`.

| Part | Content |
| --- | --- |
| `manifest.json` | The corpus schema and the identity of the recording |
| `inventory.json` | The recorded surfaces, inputs and regression origins |
| `inputs/<sha256>` | Each input once, compressed, under the digest of its original bytes |
| `pieces/<sha256>/<index>` | The parts of an input that is larger than 256 KiB |
| `cases/<surface>/<command>/<sha256 of the name>.json` | One recorded call and its result |
| `runner-inventory.json` | The recorded commands that have a Go runner |

The manifest binds the Python commit, tree, version and lock.
It also binds the recorder digest, the Unicode version and the hash seed.
The loader refuses a manifest that lacks one of these values.

A case names its surface, command, arguments, input digests and result.
The result keeps status and exit codes, payloads, diagnostic codes and locations.
It does not keep the wording of messages.
Authored data stays in the result when a field has the name `message`.

Inputs are opaque bytes.
They include invalid UTF-8, trailing whitespace and oversized probes.
Compression keeps these bytes the same under the text hygiene rules.
The corpus holds no credential, host path or private signing key.
Signing keys use an explicit recipe for a public test key.

## Comparison

`TestCorpus` runs each case with the runner of its command.
A recorded command without a runner fails the test.
A runner without a case also fails.
The inventory check compares the declared surfaces and inputs with the cases that exist.
A `complete` flag alone cannot hide a gap.

JSON numbers compare by exact decimal value.
The comparison does not convert them to floating point.
It keeps the exponent and does not expand it.
Data after the JSON value is an error.

Some values change in each run.
The comparison checks the form of a receipt identity or a publication nonce, and then replaces it.
All other values must be equal.

Three groups of cases have an approved difference between Python and Go.
Each case keeps both results and names the decision of the maintainer.
The groups are `primitive ingress-exception`, `shared carrier` and governed MCP prose refusals.

## Protection

```mermaid
flowchart LR
    Python[Python implementation] --> Recorder[Recorder in CI]
    Inputs[Examples, fixtures and test inputs] --> Recorder
    Recorder --> Corpus[(Committed corpus)]
    Corpus -->|cases and inputs checked by digest| Test[TestCorpus]
    Go[Go components and runners] --> Test
    Test -->|a difference fails| Gate[CI gate]
```

| Threat | Control | Verification |
| --- | --- | --- |
| A changed input makes a wrong result pass | The loader compares each input with its SHA-256 digest | `TestLoadRejectsAnInvalidCorpus` |
| An ambiguous file gives two results | The loader refuses unknown fields, trailing data and an unknown schema | `TestLoadRejectsAnInvalidCorpus` |
| A compressed input uses too much memory | The loader limits each piece, the piece count and the decoded size | The storage tests |
| A missing runner looks like a pass | Each recorded command needs a runner | `TestCoverage*` and `TestCorpus` |
| A recorded input holds a credential | Gitleaks scans the decoded inputs | The hygiene lane |

## Recorder

A Python recorder produced the corpus in CI from the live command, tool, route and schema registries.
The recorder used a fixed clock, fixed random streams and hash seed 0.
Input collection observed the CI tests and did not change their calls or results.
Issue #1804 removed the recorder with the Python implementation.
The committed corpus stays, and the `parity-corpus` job compares the Go components with it.
