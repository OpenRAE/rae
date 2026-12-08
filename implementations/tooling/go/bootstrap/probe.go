package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	probeTimeout    = 15 * time.Second
	maxProbeOutput  = 8192
	curlCapability  = "curl-unknown-length-max-filesize"
	reasonVersion   = "native-client-version"
	outcomePassed   = "passed"
	outcomeFailed   = "failed"
	reasonUnavailed = "native-client-unavailable"
)

var observedVersion = regexp.MustCompile(`([0-9]{1,10})[.]([0-9]{1,10})(?:[.]([0-9]{1,10}))?`)

// Plan is a native setup plan. It names prerequisites; it never runs a
// package manager.
type Plan struct {
	HostProfileID            string   `json:"host_profile_id"`
	NativeFamily             string   `json:"native_family"`
	NativeRepositoryIdentity string   `json:"native_repository_identity"`
	TrustRootRefs            []string `json:"trust_root_refs"`
	PrerequisitePackageIDs   []string `json:"host_prerequisite_package_ids"`
	HostTrustRootRefs        []string `json:"host_trust_root_refs"`
	Outcome                  string   `json:"outcome"`
	ReasonCode               string   `json:"reason_code"`
}

// Capability is one sanitized capability observation.
type Capability struct {
	CapabilityID     string `json:"capability_id"`
	Outcome          string `json:"outcome"`
	Version          string `json:"version,omitempty"`
	ObservedIdentity string `json:"observed_identity,omitempty"`
	ReasonCode       string `json:"reason_code,omitempty"`
}

// Proof is the native proof support of a platform.
type Proof struct {
	PlatformID   string `json:"platform_id"`
	ProofSupport string `json:"proof_support"`
}

// gitExecutable is the reviewed native git client of every host profile.
const gitExecutable = "/usr/bin/git"

// SetupPlan returns the reviewed native prerequisites of a host profile.
func SetupPlan(root, hostProfileID string) (Plan, error) {
	selection, _, err := hostSelection(root, hostProfileID)
	if err != nil {
		return Plan{}, err
	}
	profile := selection.Profile()
	return Plan{HostProfileID: profile.ID, NativeFamily: profile.NativeFamily, NativeRepositoryIdentity: profile.NativeRepositoryIdentity,
		TrustRootRefs: nonNil(profile.TrustRootRefs), PrerequisitePackageIDs: nonNil(profile.PrerequisitePackageIDs),
		HostTrustRootRefs: nonNil(profile.TrustRootRefs), Outcome: "not-run", ReasonCode: "operator-installs-native-prerequisites"}, nil
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// ProofSupport classifies native proof support. Only Linux x86-64 runs proofs.
func ProofSupport(platformID string) Proof {
	support := "unsupported"
	if platformID == platformLinuxX8664 {
		support = "required"
	}
	return Proof{PlatformID: platformID, ProofSupport: support}
}

// nativeProbe is one fixed capability probe.
type nativeProbe struct {
	capability string
	executable string
	minimum    [3]int
	expected   string
	file       string
	missing    string
}

// hostPaths returns the audited capability map for a platform. Tests replace it.
var hostPaths = func(linux bool) []nativeProbe { //nolint:gochecknoglobals // Test seam for the audited capability map; production never reassigns it.
	probes := []nativeProbe{{capability: "git", executable: gitExecutable}, {capability: curlCapability, executable: "/usr/bin/curl", minimum: [3]int{8, 4, 0}}}
	if linux {
		probes = append(probes, nativeProbe{capability: "sha256", executable: "/usr/bin/sha256sum"}, nativeProbe{capability: "gh-cli", executable: "/usr/bin/gh"},
			nativeProbe{capability: "dpkg-deb", executable: "/usr/bin/dpkg-deb"}, nativeProbe{capability: "prlimit", executable: "/usr/bin/prlimit"},
			nativeProbe{capability: "ca-roots", file: "/etc/ssl/certs/ca-certificates.crt", missing: "ca-store-unavailable"})
	} else {
		probes = append(probes, nativeProbe{capability: "sha256", executable: "/usr/bin/shasum"}, nativeProbe{capability: "gh-cli", executable: "/opt/homebrew/bin/gh"},
			nativeProbe{capability: "ca-roots", file: "/etc/ssl/cert.pem", missing: "ca-store-unavailable"})
	}
	return append(probes, nativeProbe{capability: "bubblewrap", executable: "/usr/bin/bwrap"}, nativeProbe{capability: "fontconfig", executable: "/usr/bin/fc-match"},
		nativeProbe{capability: "fonts", file: "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf", missing: "font-unavailable"},
		nativeProbe{capability: "locale-c-utf-8", executable: "/usr/bin/locale", expected: "C.utf8"})
}

// Inspect observes each required native capability of a host profile.
func Inspect(ctx context.Context, root, hostProfileID string) ([]Capability, error) {
	selection, _, err := hostSelection(root, hostProfileID)
	if err != nil {
		return nil, err
	}
	profile := selection.Profile()
	results := []Capability{}
	for _, probe := range hostPaths(strings.HasPrefix(profile.PlatformID, "linux-")) {
		if !slices.Contains(profile.RequiredCapabilityIDs, probe.capability) {
			continue
		}
		switch {
		case probe.file != "":
			results = append(results, fileIdentity(probe))
		case probe.expected != "":
			results = append(results, observe(ctx, probe, []string{"-a"}))
		default:
			results = append(results, observe(ctx, probe, []string{versionFlag}))
		}
	}
	return results, nil
}

func fileIdentity(probe nativeProbe) Capability {
	file, err := os.Open(probe.file)
	if err != nil {
		return Capability{CapabilityID: probe.capability, Outcome: outcomeFailed, ReasonCode: probe.missing}
	}
	defer func() { _ = file.Close() }()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return Capability{CapabilityID: probe.capability, Outcome: outcomeFailed, ReasonCode: probe.missing}
	}
	return Capability{CapabilityID: probe.capability, Outcome: outcomePassed, ObservedIdentity: hex.EncodeToString(digest.Sum(nil))}
}

// boundedOutput keeps a bounded prefix of a probe's output and its total size.
type boundedOutput struct {
	data  []byte
	total int
}

func (b *boundedOutput) Write(data []byte) (int, error) {
	if len(b.data) <= maxProbeOutput {
		b.data = append(b.data, data[:min(len(data), maxProbeOutput+1-len(b.data))]...)
	}
	b.total = min(maxProbeOutput+1, b.total+len(data))
	return len(data), nil
}

// observe runs one fixed version probe with closed input and a minimal
// environment, and returns only a sanitized result.
func observe(ctx context.Context, probe nativeProbe, args []string) Capability {
	failed := func(reason string) Capability {
		return Capability{CapabilityID: probe.capability, Outcome: outcomeFailed, ReasonCode: reason}
	}
	run, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	stdout, stderr := &boundedOutput{}, &boundedOutput{}
	command := exec.CommandContext(run, probe.executable, args...) // #nosec G204 -- audited fixed executable and arguments.
	command.Env = []string{"LC_ALL=C", "LANG=C", "PATH=/usr/bin:/bin"}
	command.Stdout, command.Stderr = stdout, stderr
	command.WaitDelay = time.Second
	err := command.Run()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && (!exited || run.Err() != nil) {
		return failed(reasonUnavailed)
	}
	if !utf8.Valid(stdout.data) || !utf8.Valid(stderr.data) {
		return failed(reasonVersion)
	}
	if err != nil {
		return failed("native-client-exit")
	}
	if stdout.total+stderr.total+1 > maxProbeOutput {
		return failed("native-client-output-limit")
	}
	observed := string(stdout.data) + "\n" + string(stderr.data)
	if probe.expected != "" {
		if !strings.Contains(observed, probe.expected) {
			return failed(reasonVersion)
		}
		return Capability{CapabilityID: probe.capability, Outcome: outcomePassed, Version: probe.expected}
	}
	match := observedVersion.FindStringSubmatch(observed)
	if match == nil {
		return failed(reasonVersion)
	}
	parts := [3]int{}
	for i, text := range match[1:] {
		parts[i], _ = strconv.Atoi(text)
	}
	if probe.minimum != [3]int{} && slices.Compare(parts[:], probe.minimum[:]) < 0 {
		return failed(reasonVersion)
	}
	return Capability{CapabilityID: probe.capability, Outcome: outcomePassed, Version: match[0]}
}
