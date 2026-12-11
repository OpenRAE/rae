//go:build !linux

package researchcapture

func publishCandidateDirectory(_, _ string) error {
	return refusal("candidate export requires the Linux no-overwrite publication primitive")
}
