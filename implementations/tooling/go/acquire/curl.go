package acquire

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

// curlExecutable is the only admitted client. Tests replace it with a fake.
var curlExecutable = "/usr/bin/curl" //nolint:gochecknoglobals // Test seam for the fixed qualified executable; production never reassigns it.

const (
	probeTimeout      = 15 * time.Second
	maxProbeOutput    = 8192
	reasonQualified   = "curl-transfer-qualified"
	maxGenericBytes   = 256 * 1024 * 1024
	maxLargeBytes     = 2 * 1024 * 1024 * 1024
	reasonUnavailable = "curl-unavailable"
)

// limits is a closed native-client budget. Every value is curl configuration
// or process supervision; none selects repository transport behavior.
type limits struct {
	id              string
	maxBytes        int64
	maxTime         int
	connectTimeout  int
	retries         int
	retryDelay      int
	retryMaxTime    int
	wallGrace       int
	lowSpeedBytes   int
	lowSpeedSeconds int
}

func budgetLimits(budget Budget) limits {
	if budget == Large {
		// The proof archive budget: curl's low-speed limit aborts a stalled
		// transfer, and the wall deadline covers the retry window.
		return limits{id: "large-object", maxBytes: maxLargeBytes, maxTime: 3600, connectTimeout: 15, retries: 2,
			retryDelay: 5, retryMaxTime: 120, wallGrace: 150, lowSpeedBytes: 64 * 1024, lowSpeedSeconds: 120}
	}
	return limits{id: "generic", maxBytes: maxGenericBytes, maxTime: 30, connectTimeout: 5, retries: 2,
		retryDelay: 1, retryMaxTime: 15, wallGrace: 5}
}

// boundsError reports a request outside the transfer contract. It is a caller
// input defect, never a transport outcome.
type boundsError string

func (e boundsError) Error() string          { return string(e) }
func (boundsError) Category() fault.Category { return fault.InvalidInput }

type transferSpec struct {
	url      string
	output   string
	maxBytes int64
	deadline int
	budget   Budget
	caCert   string
	// wall overrides the process wall deadline in tests.
	wall time.Duration
}

func (s transferSpec) arguments() ([]string, int, error) {
	parsed, err := url.Parse(s.url)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return nil, 0, boundsError("curl transfer requires a credential-free HTTPS URL")
	}
	budget := budgetLimits(s.budget)
	deadline := s.deadline
	if deadline == 0 {
		deadline = budget.maxTime
	}
	if s.maxBytes < 1 || s.maxBytes > budget.maxBytes {
		return nil, 0, boundsError("curl transfer size limit is outside the " + budget.id + " artifact budget")
	}
	if deadline < 1 || deadline > budget.maxTime {
		return nil, 0, boundsError("curl transfer deadline must be between 1 and " + strconv.Itoa(budget.maxTime) + " seconds")
	}
	args := []string{
		"--disable", "--silent", "--show-error", "--fail", "--location",
		"--proto", "=https", "--proto-redir", "=https",
		// Qualification covers HTTP/1.1. Over HTTP/2, macOS curl 8.7.1 exits
		// 56 for a size breach and does not retry a 503 (#1475).
		"--http1.1", "--max-redirs", "5",
		"--retry", strconv.Itoa(budget.retries),
		"--retry-delay", strconv.Itoa(budget.retryDelay),
		"--retry-max-time", strconv.Itoa(budget.retryMaxTime),
		"--connect-timeout", strconv.Itoa(budget.connectTimeout),
		"--max-time", strconv.Itoa(deadline),
		"--max-filesize", strconv.FormatInt(s.maxBytes, 10),
	}
	if budget.lowSpeedBytes > 0 {
		args = append(args, "--speed-limit", strconv.Itoa(budget.lowSpeedBytes), "--speed-time", strconv.Itoa(budget.lowSpeedSeconds))
	}
	if s.caCert != "" {
		args = append(args, "--cacert", s.caCert)
	}
	return append(args, "--output", s.output, s.url), deadline, nil
}

func clientEnvironment() []string { return []string{"LC_ALL=C", "LANG=C", "PATH=/usr/bin:/bin"} }

// transfer runs the client once and returns only a stable reason code. Every
// failed outcome removes the output.
func transfer(ctx context.Context, spec transferSpec) (reason string, resultErr error) {
	args, deadline, err := spec.arguments()
	if err != nil {
		return "", err
	}
	defer func() {
		if reason != reasonQualified {
			if removeErr := os.Remove(spec.output); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				resultErr = errors.Join(resultErr, removeErr)
			}
		}
	}()
	if failure, preflightErr := preflight(ctx); preflightErr != nil || failure != "" {
		return failure, preflightErr
	}
	return runClient(ctx, spec, args, deadline)
}

// runClient runs one supervised client transfer and classifies its outcome.
func runClient(ctx context.Context, spec transferSpec, args []string, deadline int) (string, error) {
	wall := time.Duration(deadline+budgetLimits(spec.budget).wallGrace) * time.Second
	if spec.wall > 0 {
		wall = spec.wall
	}
	run, cancel := context.WithTimeout(ctx, wall)
	defer cancel()
	command := exec.CommandContext(run, curlExecutable, args...) // #nosec G204 -- fixed qualified executable and fixed argv; no shell.
	command.Env = clientEnvironment()
	err := command.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if run.Err() != nil {
		return "curl-wall-deadline", nil
	}
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return exitReason(exit.ExitCode()), nil
		}
		return reasonUnavailable, nil
	}
	info, err := os.Lstat(spec.output)
	if err != nil || !info.Mode().IsRegular() || info.Size() > spec.maxBytes {
		return "curl-size-limit-bypassed", nil
	}
	return reasonQualified, nil
}

func exitReason(code int) string {
	if code == 63 {
		return "curl-size-limit-enforced"
	}
	switch code {
	case 35, 51, 58, 60, 77, 82, 83, 90, 91:
		return "curl-tls-rejected"
	}
	if code == 28 {
		return "curl-transfer-deadline"
	}
	return "curl-transfer-failed"
}

// preflight checks the client before every transfer. A banner that is not
// UTF-8 text cannot show a supported version.
func preflight(ctx context.Context) (string, error) {
	probe, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	stdout, stderr := &cappedBuffer{}, &cappedBuffer{}
	command := exec.CommandContext(probe, curlExecutable, "--version") // #nosec G204 -- fixed qualified executable.
	command.Env = clientEnvironment()
	command.Stdout = stdout
	command.Stderr = stderr
	command.WaitDelay = time.Second
	err := command.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil && (probe.Err() != nil || !isExit(err)) {
		return reasonUnavailable, nil
	}
	if !utf8.Valid(stdout.data) || !utf8.Valid(stderr.data) {
		return "curl-version-inadequate", nil
	}
	if err != nil {
		return reasonUnavailable, nil
	}
	if stdout.total+stderr.total+1 > maxProbeOutput || !supportedVersion(string(stdout.data)) {
		return "curl-version-inadequate", nil
	}
	return "", nil
}

func isExit(err error) bool {
	_, ok := errors.AsType[*exec.ExitError](err)
	return ok
}

// cappedBuffer keeps a bounded prefix and counts the total output.
type cappedBuffer struct {
	data  []byte
	total int
}

func (b *cappedBuffer) Write(data []byte) (int, error) {
	if len(b.data) <= maxProbeOutput {
		b.data = append(b.data, data[:min(len(data), maxProbeOutput+1-len(b.data))]...)
	}
	b.total = min(maxProbeOutput+1, b.total+len(data))
	return len(data), nil
}

var versionPattern = regexp.MustCompile(`([0-9]{1,10})[.]([0-9]{1,10})[.]([0-9]{1,10})`)

// supportedVersion reports whether a curl banner shows version 8.4.0 or newer,
// the qualified floor for unknown-length size limits.
func supportedVersion(banner string) bool {
	match := versionPattern.FindStringSubmatch(banner)
	if match == nil {
		return false
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	return major > 8 || major == 8 && minor >= 4
}

// CheckTransfer refuses a locator or size outside the transfer contract of a
// budget before any transfer starts.
func CheckTransfer(locator string, size int64, budget Budget) error {
	_, _, err := transferSpec{url: locator, output: "-", maxBytes: size, budget: budget}.arguments()
	return err
}
