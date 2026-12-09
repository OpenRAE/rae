package governance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const (
	researchEnvelopeBytes = 64 << 20
	researchEnvelopeDepth = 1024
	researchCatalogOp     = "check-relation-catalog"
	researchClaimOp       = "check-claim-binding"
)

type observationRequest struct {
	Version   int    `json:"version"`
	Operation string `json:"operation"`
	Input     any    `json:"input"`
}

type observationRefusal struct {
	code    string
	message string
}

type researchObserver struct {
	file *os.File
	dir  string
}

func openResearchObserver(path, pin string) (*researchObserver, error) {
	want, err := hex.DecodeString(pin)
	if err != nil || len(want) != sha256.Size || !filepath.IsAbs(path) || secretPath(path) {
		return nil, errors.New("observer requires an absolute executable and SHA-256 pin")
	}
	clean := filepath.Clean(path)
	dir, err := repositoryDirectory(filepath.Dir(clean))
	if err != nil || dir != filepath.Dir(clean) {
		return nil, errors.New("observer executable path is unavailable or uses a symbolic link")
	}
	file, err := os.OpenFile(clean, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 G703 -- This is a caller-selected local executable with an independent digest.
	if err != nil {
		return nil, err
	}
	if err := verifyResearchExecutable(file, want); err != nil {
		_ = file.Close()
		return nil, err
	}
	return &researchObserver{file: file, dir: filepath.Dir(clean)}, nil
}

func verifyResearchExecutable(file *os.File, want []byte) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 || info.Size() == math.MaxInt64 {
		return errors.New("observer executable is not a trusted regular executable")
	}
	hash := sha256.New()
	read, err := io.Copy(hash, io.LimitReader(file, info.Size()+1))
	if err != nil {
		return err
	}
	after, err := file.Stat()
	if err != nil || read != info.Size() || !after.ModTime().Equal(info.ModTime()) || !bytes.Equal(hash.Sum(nil), want) {
		return errors.New("observer executable SHA-256 mismatch")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return nil
}

type observationOutput struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
	cancel   context.CancelFunc
}

func (output *observationOutput) Write(data []byte) (int, error) {
	if len(data) > output.limit-output.buffer.Len() {
		output.overflow = true
		output.cancel()
		return 0, errors.New("observer output exceeds its byte limit")
	}
	return output.buffer.Write(data)
}

func (observer *researchObserver) request(ctx context.Context, operation string, input any) (*mapping, *observationRefusal, error) {
	message, err := json.Marshal(observationRequest{Version: 1, Operation: operation, Input: input})
	if err != nil {
		return nil, nil, err
	}
	if len(message) > researchEnvelopeBytes {
		return nil, nil, errors.New("observer request exceeds its byte limit")
	}
	ctx, cancel := context.WithTimeout(ctx, 600*time.Second)
	defer cancel()
	stdout := observationOutput{limit: researchEnvelopeBytes, cancel: cancel}
	stderr := observationOutput{limit: 16 << 10, cancel: cancel}
	// The inherited descriptor binds execution to the executable checked above.
	cmd := exec.CommandContext(ctx, "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{observer.file}
	cmd.Dir, cmd.Env = observer.dir, []string{}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(message), &stdout, &stderr
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if stdout.overflow || stderr.overflow {
		return nil, nil, errors.New("observer output exceeds its byte limit")
	}
	if cancelled := ctx.Err(); cancelled != nil {
		return nil, nil, cancelled
	}
	if err != nil || stderr.buffer.Len() != 0 {
		return nil, nil, errors.New("observer execution failed")
	}
	return parseObservation(operation, stdout.buffer.Bytes())
}

func parseObservation(operation string, data []byte) (*mapping, *observationRefusal, error) {
	limits := ingress.Limits{MaxBytes: researchEnvelopeBytes, MaxDepth: researchEnvelopeDepth}
	if _, err := ingress.Parse(data, limits, ingress.Object); err != nil {
		return nil, nil, errors.New("invalid observer response envelope")
	}
	value, err := decodeJSON(data, researchEnvelopeBytes, true)
	if err != nil {
		return nil, nil, errors.New("invalid observer response envelope")
	}
	envelope := object(value)
	if envelope.size() != 3 || envelope.get("version") != json.Number("1") || envelope.get("operation") != operation {
		return nil, nil, errors.New("observer response does not match the request")
	}
	if result := object(envelope.get("result")); result != nil {
		return result, nil, nil
	}
	refusal := object(envelope.get("refusal"))
	code, _ := refusal.get("code").(string)
	message, _ := refusal.get("message").(string)
	_, diagnosticList := refusal.get("diagnostics").([]any)
	if refusal.size() != 3 || code == "" || message == "" || !diagnosticList {
		return nil, nil, errors.New("invalid observer response result")
	}
	return nil, &observationRefusal{code: code, message: message}, nil
}

func (observer *researchObserver) checkDocument(ctx context.Context, operation string, data []byte) (observationRefusal, error) {
	result, refusal, err := observer.request(ctx, operation, struct {
		Document []byte `json:"document"`
	}{Document: data})
	if err != nil {
		return observationRefusal{}, err
	}
	if refusal != nil {
		return *refusal, nil
	}
	if result.size() != 0 {
		return observationRefusal{}, errors.New("observer returned unexpected data for a document check")
	}
	return observationRefusal{}, nil
}

func (observer *researchObserver) checkFixture(ctx context.Context, contract, kind string, document []byte) (*observationRefusal, error) {
	result, refusal, err := observer.request(ctx, "check-contract-fixture", struct {
		Contract string `json:"contract_id"`
		Kind     string `json:"kind"`
		Document []byte `json:"document"`
	}{Contract: contract, Kind: kind, Document: document})
	if err != nil {
		return nil, err
	}
	if refusal == nil && result.size() != 0 {
		return nil, errors.New("invalid contract fixture observation")
	}
	return refusal, nil
}
