package release

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

func verifyArguments(filename string, identity releaseIdentity, workflow string) []string {
	return []string{"attestation", "verify", filename, "--repo", identity.Repository, "--signer-workflow", workflow, "--source-digest", identity.WorkflowSHA, "--signer-digest", identity.WorkflowSHA, "--format", "json"}
}

func verifyStatement(data []byte, expected releaseIdentity, record asset) error {
	var result []struct {
		VerificationResult struct {
			Statement struct {
				PredicateType string `json:"predicateType"`
				Subjects      []struct {
					Name   string            `json:"name"`
					Digest map[string]string `json:"digest"`
				} `json:"subject"`
				Predicate struct {
					BuildDefinition struct {
						Dependencies []struct {
							URI    string            `json:"uri"`
							Digest map[string]string `json:"digest"`
						} `json:"resolvedDependencies"`
					} `json:"buildDefinition"`
					RunDetails struct {
						Metadata struct {
							Invocation string `json:"invocationId"`
						} `json:"metadata"`
					} `json:"runDetails"`
				} `json:"predicate"`
			} `json:"statement"`
		} `json:"verificationResult"`
	}
	if json.Unmarshal(data, &result) != nil || len(result) != 1 {
		return refuse("admission-run-identity-mismatch")
	}
	statement := result[0].VerificationResult.Statement
	invocation := "https://github.com/" + expected.Repository + "/actions/runs/" + expected.RunID + "/attempts/" + expected.RunAttempt
	if statement.PredicateType != "https://slsa.dev/provenance/v1" || statement.Predicate.RunDetails.Metadata.Invocation != invocation {
		return refuse("admission-run-identity-mismatch")
	}
	dependencies := statement.Predicate.BuildDefinition.Dependencies
	if len(dependencies) != 1 || dependencies[0].URI != "git+https://github.com/"+expected.Repository || dependencies[0].Digest["gitCommit"] != expected.SourceSHA {
		return refuse("admission-run-identity-mismatch")
	}
	matches := 0
	for _, subject := range statement.Subjects {
		if subject.Digest["sha256"] == record.SHA256 && path.Base(subject.Name) == record.Filename {
			matches++
		}
	}
	if matches != 1 {
		return refuse("admission-subject-digest-mismatch")
	}
	return nil
}

func parseVerifier(data []byte) (producer, error) {
	if len(data) > verifierLimit {
		return producer{}, refuse("verifier-output-oversized")
	}
	value, err := ingress.Parse(data, ingress.Limits{MaxBytes: verifierLimit, MaxDepth: 512}, ingress.Array)
	if err != nil {
		if parse, ok := errors.AsType[*ingress.Error](err); ok && parse.Code == ingress.InvalidRoot {
			return producer{}, refuse("verifier-no-attestation")
		}
		return producer{}, refuse("verifier-output-unparsable")
	}
	entries, ok := value.([]any)
	if !ok || len(entries) == 0 {
		return producer{}, refuse("verifier-no-attestation")
	}
	if len(entries) != 1 {
		return producer{}, refuse("verifier-ambiguous-attestation")
	}
	cert := verifierObject(verifierObject(verifierObject(entries[0], "verificationResult"), "signature"), "certificate")
	issuer, _ := cert["issuer"].(string)
	if issuer == "" {
		return producer{}, refuse("verifier-identity-absent")
	}
	repositoryURI, _ := cert["sourceRepositoryURI"].(string)
	workflowURI, _ := cert["buildSignerURI"].(string)
	repository, repoOK := strings.CutPrefix(repositoryURI, "https://github.com/")
	workflow, workflowOK := strings.CutPrefix(workflowURI, "https://github.com/")
	if !repoOK || !workflowOK {
		return producer{}, refuse("verifier-identity-untrusted-host")
	}
	return producer{Issuer: issuer, Repository: repository, WorkflowRef: workflow}, nil
}

func verifierObject(value any, key string) map[string]any {
	object, _ := value.(map[string]any)
	child, _ := object[key].(map[string]any)
	return child
}

func collectAttestations(ctx context.Context, assets []asset, paths map[string]string, expectedIdentity releaseIdentity, workflow string, run func(context.Context, []string) ([]byte, error)) (map[string]producer, error) {
	verified := map[string]producer{}
	for _, record := range assets {
		data, err := run(ctx, verifyArguments(paths[record.Filename], expectedIdentity, workflow))
		if err != nil {
			return nil, err
		}
		observed, err := parseVerifier(data)
		if err != nil {
			return nil, err
		}
		if checkErr := verifyStatement(data, expectedIdentity, record); checkErr != nil {
			return nil, checkErr
		}
		verified[record.SHA256] = observed
	}
	return verified, nil
}
