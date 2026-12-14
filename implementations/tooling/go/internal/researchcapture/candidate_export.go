package researchcapture

// Platform wiring is fixed before callers run; it is not caller configuration.
var publishCandidateDirectory = unsupportedCandidatePublication //nolint:gochecknoglobals // A platform implementation is bound once during package initialization.

func unsupportedCandidatePublication(_, _ string) error {
	return refusal("candidate export requires the Linux no-overwrite publication primitive")
}
