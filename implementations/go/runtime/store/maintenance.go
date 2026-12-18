package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type maintenanceArgs struct {
	verb, store, backup, target, run string
	replace, help                    bool
}

// RunMaintenance runs the store subcommand and returns its process exit status.
func RunMaintenance(ctx context.Context, args []string, output, diagnostics io.Writer) int {
	request, ok := parseMaintenance(args)
	if !ok {
		if _, err := fmt.Fprintln(diagnostics, "usage: raes runtime store {check|backup|restore} --help"); err != nil {
			return maintenanceOutputFailure(ctx)
		}
		return 2
	}
	if request.help {
		if _, err := fmt.Fprintln(output, "usage: raes runtime store "+maintenanceUsage(request.verb)); err != nil {
			return maintenanceOutputFailure(ctx)
		}
		return 0
	}
	if err := maintain(ctx, request); err != nil {
		if _, known := fault.CategoryOf(err); !known {
			return maintenanceOutputFailure(ctx)
		}
		if _, err := fmt.Fprintln(diagnostics, "control-plane-store-"+request.verb+"-failed"); err != nil {
			return maintenanceOutputFailure(ctx)
		}
		return 1
	}
	if _, err := fmt.Fprintln(output, "control-plane-store-"+request.verb+"-succeeded"); err != nil {
		return maintenanceOutputFailure(ctx)
	}
	return 0
}

const (
	checkVerb   = "check"
	restoreVerb = "restore"
)

func parseMaintenance(args []string) (maintenanceArgs, bool) {
	if len(args) == 0 || maintenanceUsage(args[0]) == "" {
		return maintenanceArgs{}, false
	}
	out := maintenanceArgs{verb: args[0]}
	var paths []string
	var seen parsedFlags
	for i := 1; i < len(args); i++ {
		value := args[i]
		switch {
		case value == "--":
			paths = append(paths, args[i+1:]...)
			i = len(args)
		case value == "--help":
			out.help = true
			return out, true
		case value != "-" && strings.HasPrefix(value, "-"):
			consumed, ok := out.parseFlag(&seen, args[i:])
			if !ok {
				return out, false
			}
			i += consumed
		default:
			paths = append(paths, value)
		}
	}
	valid := seen.target && seen.run && setMaintenancePaths(&out, paths)
	return out, valid
}

type parsedFlags struct{ target, run bool }

func (out *maintenanceArgs) parseFlag(seen *parsedFlags, args []string) (int, bool) {
	name, value, inline := strings.Cut(args[0], "=")
	if name == "--replace" {
		out.replace = !inline && out.verb != checkVerb
		return 0, out.replace
	}
	if name != "--target" && name != "--run-scope" {
		return 0, false
	}
	consumed := 0
	if !inline {
		if len(args) < 2 {
			return 0, false
		}
		consumed, value = 1, args[1]
	}
	if name == "--target" {
		out.target, seen.target = "target:"+value, true
	} else {
		out.run, seen.run = value, true
	}
	return consumed, true
}

func setMaintenancePaths(out *maintenanceArgs, paths []string) bool {
	if out.verb == checkVerb {
		if len(paths) != 1 {
			return false
		}
		out.store = paths[0]
		return true
	}
	if len(paths) != 2 {
		return false
	}
	out.store, out.backup = paths[0], paths[1]
	if out.verb == restoreVerb {
		out.backup, out.store = out.store, out.backup
	}
	return true
}

func maintenanceUsage(verb string) string {
	switch verb {
	case checkVerb:
		return "check STORE_PATH --target TEXT --run-scope TEXT"
	case "backup":
		return "backup STORE_PATH BACKUP_PATH --target TEXT --run-scope TEXT [--replace]"
	case restoreVerb:
		return "restore BACKUP_PATH STORE_PATH --target TEXT --run-scope TEXT [--replace]"
	default:
		return ""
	}
}

func maintain(ctx context.Context, request maintenanceArgs) (err error) {
	if !validTarget(request.target) || !runIdentifier.MatchString(request.run) {
		return errInvalidScope
	}
	// A copy needs an exclusive rename, so refuse it before any write.
	if request.verb != checkVerb && !host.copies {
		return errUnavailableStore
	}
	if request.verb == restoreVerb {
		return restore(ctx, request)
	}
	store, lease, err := admitMaintenance(ctx, request)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close(), lease.Close()) }() //nolint:contextcheck // Close the owner even when the command context is cancelled.
	if request.verb == checkVerb {
		return nil
	}
	return backup(ctx, request, store, lease)
}

//nolint:ireturn // The store exposes the provider ownership interface.
func admitMaintenance(ctx context.Context, request maintenanceArgs) (*durableLedger, provider.OwnerLease, error) {
	store, err := newSQLite(request.store, false, true)
	if err != nil {
		return nil, nil, err
	}
	lease, err := store.Acquire(ctx, request.target)
	if err != nil {
		return nil, nil, err
	}
	if err := store.admit(ctx, request.target, request.run, false); err != nil {
		return nil, nil, errors.Join(err, store.Close(), lease.Close()) //nolint:contextcheck // Close the owner even when admission was cancelled.
	}
	return store, lease, nil
}

func maintenanceOutputFailure(ctx context.Context) int {
	slog.ErrorContext(ctx, "application stopped after an unexpected error")
	return 70
}
