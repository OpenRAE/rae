// Command prooftool admits the pinned formal tools and replays the
// participant-opacity proof offline.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

const (
	proofFamily      = "proof"
	platformBoundary = "platform_boundary"
)

type refusal string

func (e refusal) Error() string          { return string(e) }
func (refusal) Category() fault.Category { return fault.EvidenceIntegrity }

type usageError string

func (e usageError) Error() string { return string(e) }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	status := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}

func run(ctx context.Context, args []string, out, stderr io.Writer) int {
	global := flag.NewFlagSet("prooftool", flag.ContinueOnError)
	global.SetOutput(stderr)
	root := global.String("repo-root", ".", "repository root")
	if err := global.Parse(args); err != nil || global.NArg() < 2 {
		_, _ = fmt.Fprintln(stderr, "usage: prooftool [--repo-root DIR] isabelle|mcrl2|proof COMMAND")
		return 2
	}
	family, operation := global.Arg(0), global.Arg(1)
	status, err := dispatch(ctx, *root, family, operation, global.Args()[2:], out)
	if err == nil {
		return status
	}
	switch {
	case family == mcrl2ID && operation != "compare":
		if _, usage := errors.AsType[usageError](err); !usage {
			_, _ = fmt.Fprintln(out, "mcrl2: tool admission failed")
			return 1
		}
	case family == isabelleID:
		family = "isabelle-tool"
	case family == proofFamily:
		family = "participant-opacity-proof"
	}
	if _, usage := errors.AsType[usageError](err); usage {
		_, _ = fmt.Fprintln(stderr, family+":", err)
		return 2
	}
	if _, known := fault.CategoryOf(err); known {
		_, _ = fmt.Fprintln(stderr, family+":", err)
		return 1
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		_, _ = fmt.Fprintln(stderr, family+":", err)
		return 1
	}
	_, _ = fmt.Fprintln(stderr, family+": the operation could not complete")
	return 70
}

func options(operation string, args []string, define func(*flag.FlagSet)) error {
	flags := flag.NewFlagSet(operation, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if define != nil {
		define(flags)
	}
	if err := flags.Parse(args); err != nil {
		return usageError(err.Error())
	}
	if flags.NArg() != 0 {
		return usageError("unexpected positional argument")
	}
	return nil
}

func dispatch(ctx context.Context, root, family, operation string, args []string, out io.Writer) (int, error) {
	switch family {
	case isabelleID:
		return runIsabelle(ctx, root, operation, args, out)
	case mcrl2ID:
		return 0, runMcrl2(ctx, root, operation, args, out)
	case proofFamily:
		return 0, runProof(ctx, root, operation, args, out)
	default:
		return 0, usageError("unknown tool family")
	}
}

func runIsabelle(ctx context.Context, root, operation string, args []string, out io.Writer) (int, error) {
	switch operation {
	case "acquire":
		return 0, runAcquire(ctx, root, isabelleSelection(), args, out)
	case "describe-tree":
		return 0, runDescribe(ctx, root, args, out)
	case "preflight":
		if err := options(operation, args, nil); err != nil {
			return 0, err
		}
		return proofHostPreflight(ctx, root, out)
	case "qualification-closure":
		if err := options(operation, args, nil); err != nil {
			return 0, err
		}
		return 0, qualifyIsabelleClosure(ctx, root, out)
	case "require", "check-installation", "verify":
		if err := options(operation, args, nil); err != nil {
			return 0, err
		}
		return 0, verifyIsabelleCommand(ctx, root, operation, out)
	default:
		return 0, usageError("unknown Isabelle command")
	}
}

func runDescribe(ctx context.Context, root string, args []string, out io.Writer) error {
	var local string
	if err := options("describe-tree", args, func(flags *flag.FlagSet) {
		flags.StringVar(&local, "local-input", "", "archive file")
	}); err != nil {
		return err
	}
	if local == "" {
		return usageError("describe-tree requires --local-input")
	}
	result, err := describeIsabelle(ctx, root, local)
	if err != nil {
		return err
	}
	return writeJSON(out, result)
}

func verifyIsabelleCommand(ctx context.Context, root, operation string, out io.Writer) error {
	if operation != "verify" {
		_, err := requireInstallation(ctx, root, isabelleSelection())
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, "Isabelle installation verified")
		return err
	}
	session, err := checkedSession(root)
	if err != nil {
		return err
	}
	result, err := replayIsabelle(ctx, root, session)
	if err != nil {
		return err
	}
	return writeJSON(out, result)
}

func runAcquire(ctx context.Context, root string, tool toolSelection, args []string, out io.Writer) error {
	var local, locator string
	err := options("acquire", args, func(flags *flag.FlagSet) {
		flags.StringVar(&local, "local-input", "", "archive file")
		if tool.id == isabelleID {
			flags.StringVar(&locator, "locator-ref", "", "approved source locator")
		}
	})
	if err != nil {
		return err
	}
	if installErr := acquireInstallation(ctx, root, tool, local, locator); installErr != nil {
		return installErr
	}
	if tool.id == isabelleID {
		_, err = fmt.Fprintln(out, "acquired "+isabelleHome)
		return err
	}
	_, err = fmt.Fprintln(out, "mcrl2: admitted installation verified")
	return err
}

func runMcrl2(ctx context.Context, root, operation string, args []string, out io.Writer) error {
	switch operation {
	case "acquire":
		return runAcquire(ctx, root, mcrl2Selection(), args, out)
	case "compare":
		return runCompare(ctx, root, args, out)
	case "require", "check-installation":
		if err := options(operation, args, nil); err != nil {
			return err
		}
		if _, err := requireInstallation(ctx, root, mcrl2Selection()); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, "mcrl2: admitted installation verified")
		return err
	default:
		return usageError("unknown mCRL2 command")
	}
}

func runCompare(ctx context.Context, root string, args []string, out io.Writer) error {
	var left, right, mode string
	var formula bool
	if err := options("compare", args, func(flags *flag.FlagSet) {
		flags.StringVar(&left, "left", "", "left AUT model")
		flags.StringVar(&right, "right", "", "right AUT model")
		flags.StringVar(&mode, "mode", "", "comparison mode")
		flags.BoolVar(&formula, "formula", false, "return a counterexample candidate on a negative decision")
	}); err != nil {
		return err
	}
	if left == "" || right == "" || mode == "" {
		return usageError("compare requires --left, --right and --mode")
	}
	result, err := compareModels(ctx, root, left, right, mode, formula)
	if err != nil {
		return err
	}
	return writeJSON(out, result)
}

func bytesDigest(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func writeJSON(out io.Writer, value any) error {
	return json.NewEncoder(out).Encode(value)
}

func isabelleResult() map[string]any {
	result := map[string]any{"filesystem": "allowlisted-runtime-session-and-private-state-only", "locale": locale,
		"network": "blocked-by-bubblewrap-network-namespace", platformBoundary: platform, "prover": "Isabelle/HOL",
		"prover_version": isabelleHome, "result": "kernel-checked", "session": sessionID}
	encoded, err := json.Marshal(result)
	if err != nil {
		panic(err)
	}
	result["result_digest"] = "sha256:" + bytesDigest(encoded)
	return result
}
