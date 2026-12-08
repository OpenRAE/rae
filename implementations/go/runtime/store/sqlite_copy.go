package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
	"modernc.org/sqlite"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type copyDirectory struct {
	path string
	root *os.Root
	dir  *os.File
	id   fs.FileInfo
}

func (d copyDirectory) check() error {
	info, err := os.Lstat(d.path)
	if err != nil || !safeDirectory(info) || info.Mode().Perm() != privateDirectory || !os.SameFile(info, d.id) {
		return errOwnerLost
	}
	return nil
}

func (d copyDirectory) stage(prefix string) (string, error) {
	if err := d.check(); err != nil {
		return "", err
	}
	name := prefix + rand.Text() + ".sqlite3"
	file, err := d.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, privateFile)
	if err != nil {
		return "", errUnavailableStore
	}
	if err := file.Close(); err != nil {
		_ = d.root.Remove(name)
		return "", errUnavailableStore
	}
	return name, nil
}
func (d copyDirectory) removeStage(name string) {
	_ = d.root.Remove(name)
	for _, suffix := range sidecarSuffixes() {
		_ = d.root.Remove(name + suffix)
	}
}

func (d copyDirectory) destination(name string, replace bool) (fs.FileInfo, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	existing, err := inspectedFile(d.root, name, true)
	if err != nil {
		return nil, err
	}
	if existing != nil && !replace {
		return nil, provider.ErrConflict
	}
	if err := verifySidecars(d.root, name, false); err != nil {
		return nil, err
	}
	return existing, nil
}

func (d copyDirectory) publish(stage, name string, previous fs.FileInfo) (bool, error) {
	if err := d.check(); err != nil {
		return false, err
	}
	actual, err := d.destination(name, previous != nil)
	if err != nil {
		return false, err
	}
	if previous == nil {
		if actual != nil {
			return false, provider.ErrConflict
		}
		fd := int(d.dir.Fd())
		err = unix.Renameat2(fd, stage, fd, name, unix.RENAME_NOREPLACE)
		if errors.Is(err, fs.ErrExist) {
			return false, provider.ErrConflict
		}
	} else {
		if actual == nil || !os.SameFile(actual, previous) {
			return false, provider.ErrConflict
		}
		err = d.root.Rename(stage, name)
	}
	if err != nil {
		return false, errUnavailableStore
	}
	return true, errors.Join(syncFile(d.root, name), syncDirectory(d.dir))
}

func copySQLite(ctx context.Context, source *sql.Conn, destination string) error {
	return source.Raw(func(driver any) (err error) {
		backupDriver, ok := driver.(interface {
			NewBackup(destination string) (*sqlite.Backup, error)
		})
		if !ok {
			return errUnavailableStore
		}
		if cancelErr := ctx.Err(); cancelErr != nil {
			return cancelErr
		}
		backup, err := backupDriver.NewBackup(sqliteURI(destination, "rw"))
		if err != nil {
			return sqlFailure(ctx, err)
		}
		defer func() {
			if finishErr := backup.Finish(); finishErr != nil {
				err = errors.Join(err, sqlFailure(ctx, finishErr))
			}
		}()
		return stepBackup(ctx, backup)
	})
}

func stepBackup(ctx context.Context, backup *sqlite.Backup) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		more, err := backup.Step(128)
		if err != nil {
			return sqlFailure(ctx, err)
		}
		if !more {
			return nil
		}
	}
}

func prepareCopy(ctx context.Context, source *sqlStore, destination copyDirectory, stage, mode string,
	request maintenanceArgs, stop bool) error {
	if err := destination.check(); err != nil {
		return err
	}
	path := filepath.Join(destination.path, stage)
	if err := copySQLite(ctx, source.connection, path); err != nil {
		return err
	}
	image, err := openSQLite(ctx, path, "rw")
	if err != nil {
		return err
	}
	validateErr := validateCopy(ctx, image, request, mode, stop)
	if err := errors.Join(validateErr, image.close()); err != nil {
		return err
	}
	if err := verifySidecars(destination.root, stage, false); err != nil {
		return err
	}
	return syncFile(destination.root, stage)
}

func validateCopy(ctx context.Context, image *sqlStore, request maintenanceArgs, mode string, stop bool) error {
	if err := validateSQLite(ctx, image); err != nil {
		return err
	}
	if err := image.transact(ctx, func(rows cells) error {
		meta, found, err := readCatalog(ctx, rows)
		if err != nil {
			return err
		}
		if !found || meta.Target != request.target || meta.Run != request.run {
			return errScopeConflict
		}
		if err := validateLedger(ctx, rows, meta); err != nil {
			return err
		}
		if !stop {
			return nil
		}
		meta.Stopped = true
		return writeCatalog(ctx, rows, meta)
	}); err != nil {
		return err
	}
	statement := "PRAGMA journal_mode=DELETE"
	if mode == walJournalMode {
		statement = setWALJournal
	}
	var journalMode string
	if err := image.connection.QueryRowContext(ctx, statement).Scan(&journalMode); err != nil {
		return sqlFailure(ctx, err)
	}
	if journalMode != mode {
		return errUnavailableStore
	}
	return nil
}
