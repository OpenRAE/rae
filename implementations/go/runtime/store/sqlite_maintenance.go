package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

var uncertainRestores struct { //nolint:gochecknoglobals // An uncertain restore keeps its operating-system lease until process exit.
	sync.Mutex

	owners []*localOwner
}

func backup(ctx context.Context, request maintenanceArgs, store *durableLedger, lease provider.OwnerLease) (err error) {
	name := filepath.Base(request.backup)
	if !validCopyPath(request.backup) || runtimeFilename(name) {
		return errInvalidScope
	}
	path, err := storeDirectory(filepath.Dir(request.backup))
	if err != nil {
		return errInvalidScope
	}
	root, dir, id, err := writableDirectory(path, true, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeCopyDirectory(root, dir)) }()
	destination := copyDirectory{path: path, root: root, dir: dir, id: id}
	previous, err := destination.destination(name, request.replace)
	if err != nil {
		return err
	}
	stage, err := destination.stage(".backup-")
	if err != nil {
		return err
	}
	defer destination.removeStage(stage)
	conn, ok := store.engine.(*sqlStore)
	if !ok {
		return errUnavailableStore
	}
	if copyErr := prepareCopy(ctx, conn, destination, stage, "delete", request, false); copyErr != nil {
		return copyErr
	}
	if leaseErr := lease.AssertOwner(); leaseErr != nil {
		return leaseErr
	}
	_, err = destination.publish(stage, name, previous)
	return err
}

func runtimeFilename(name string) bool {
	if name == databaseName || name == lockName {
		return true
	}
	for _, suffix := range sidecarSuffixes() {
		if name == databaseName+suffix {
			return true
		}
	}
	return false
}

func closeCopyDirectory(root *os.Root, dir *os.File) error {
	if err := errors.Join(root.Close(), dir.Close()); err != nil {
		return errUnavailableStore
	}
	return nil
}

func validCopyPath(path string) bool {
	if path == "" || len(path) > 4096 {
		return false
	}
	name := filepath.Base(path)
	return name != "." && name != ".." && name != string(filepath.Separator)
}

func restore(ctx context.Context, request maintenanceArgs) (err error) {
	if !validCopyPath(request.backup) {
		return errInvalidScope
	}
	path, err := storeDirectory(request.store)
	if err != nil {
		return err
	}
	owner, err := acquireLocal(ctx, path, true, true)
	if err != nil {
		return err
	}
	release := true
	defer func() {
		if release {
			err = errors.Join(err, owner.close())
		}
	}()
	destination := copyDirectory{path: path, root: owner.root, dir: owner.dir, id: owner.dirID}
	previous, err := restoreDestination(destination, request.replace)
	if err != nil {
		return err
	}
	confirmed, err := restoreImage(ctx, request, owner, destination, previous)
	if !confirmed {
		release = false
		uncertainRestores.Lock()
		uncertainRestores.owners = append(uncertainRestores.owners, owner)
		uncertainRestores.Unlock()
	}
	return err
}

func restoreDestination(destination copyDirectory, replace bool) (fs.FileInfo, error) {
	previous, err := inspectedFile(destination.root, databaseName, true)
	if err != nil {
		return nil, err
	}
	if previous != nil && !replace {
		return nil, provider.ErrConflict
	}
	if err := verifySidecars(destination.root, databaseName, previous != nil); err != nil {
		return nil, err
	}
	return previous, nil
}

func restoreImage(ctx context.Context, request maintenanceArgs, owner *localOwner, destination copyDirectory, previous fs.FileInfo) (bool, error) {
	stage, err := destination.stage(".restore-")
	if err != nil {
		return true, err
	}
	defer destination.removeStage(stage)
	if sourceErr := copyRestoreSource(ctx, request, destination, stage, previous); sourceErr != nil {
		return true, sourceErr
	}
	retained, err := retainPrevious(ctx, request, destination, previous)
	if err != nil {
		return true, err
	}
	if ownerErr := owner.check(ctx); ownerErr != nil {
		return true, ownerErr
	}
	stageID, err := inspectedFile(destination.root, stage, false)
	if err != nil || stageID == nil {
		return true, errUnavailableStore
	}
	published, err := destination.publish(stage, databaseName, previous)
	if err == nil || !published {
		return true, err
	}
	if rollbackErr := rollbackRestore(destination, stageID, retained); rollbackErr != nil {
		return false, errOwnerLost
	}
	return true, err
}

func copyRestoreSource(ctx context.Context, request maintenanceArgs, destination copyDirectory, stage string, previous fs.FileInfo) (err error) {
	sourceDir, err := storeDirectory(filepath.Dir(request.backup))
	if err != nil {
		return err
	}
	root, dir, id, err := writableDirectory(sourceDir, false, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeCopyDirectory(root, dir)) }()
	sourceDirectory := copyDirectory{path: sourceDir, root: root, dir: dir, id: id}
	name := filepath.Base(request.backup)
	source, err := inspectedFile(root, name, true)
	if err != nil || source == nil {
		return errUnavailableStore
	}
	if previous != nil && os.SameFile(source, previous) {
		return errInvalidScope
	}
	if sidecarErr := verifySidecars(root, name, false); sidecarErr != nil {
		return sidecarErr
	}
	conn, err := openSQLite(ctx, filepath.Join(sourceDir, name), "ro")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.close()) }()
	if _, err := samePrivateFile(root, name, source); err != nil {
		return err
	}
	if err := prepareCopy(ctx, conn, destination, stage, walJournalMode, request, true); err != nil {
		return err
	}
	if _, err := samePrivateFile(root, name, source); err != nil {
		return err
	}
	return errors.Join(sourceDirectory.check(), verifySidecars(root, name, false))
}

func retainPrevious(ctx context.Context, request maintenanceArgs, destination copyDirectory, previous fs.FileInfo) (name string, err error) {
	if previous == nil {
		return "", nil
	}
	conn, err := openSQLite(ctx, filepath.Join(destination.path, databaseName), "rw")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, conn.close()) }()
	if _, identityErr := samePrivateFile(destination.root, databaseName, previous); identityErr != nil {
		return "", identityErr
	}
	stage, err := destination.stage(".pre-restore-")
	if err != nil {
		return "", err
	}
	defer destination.removeStage(stage)
	if copyErr := prepareCopy(ctx, conn, destination, stage, walJournalMode, request, false); copyErr != nil {
		return "", copyErr
	}
	name = stage[1:]
	_, err = destination.publish(stage, name, nil)
	return name, err
}

func rollbackRestore(destination copyDirectory, installed fs.FileInfo, retained string) error {
	if err := destination.check(); err != nil {
		return err
	}
	if _, err := samePrivateFile(destination.root, databaseName, installed); err != nil {
		return err
	}
	if err := verifySidecars(destination.root, databaseName, false); err != nil {
		return err
	}
	if retained == "" {
		if err := destination.root.Remove(databaseName); err != nil {
			return errUnavailableStore
		}
	} else {
		if err := destination.root.Rename(retained, databaseName); err != nil {
			return errUnavailableStore
		}
		if err := syncFile(destination.root, databaseName); err != nil {
			return err
		}
	}
	return syncDirectory(destination.dir)
}
