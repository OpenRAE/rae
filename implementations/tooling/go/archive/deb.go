package archive

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// Fixed native decoder and its host limits. Tests replace the executables.
var (
	prlimitExecutable = "/usr/bin/prlimit"  //nolint:gochecknoglobals // Test seam for the fixed qualified executable; production never reassigns it.
	dpkgDebExecutable = "/usr/bin/dpkg-deb" //nolint:gochecknoglobals // Test seam for the fixed qualified executable; production never reassigns it.
)

const (
	debOutputBytes = 256 * 1024 * 1024
	processWall    = 45 * time.Second
)

var errBoundedTool = errors.New("bounded-tool-failed")

// admitDebian decodes only the filesystem tar with the maintained decoder,
// without installing the package or running its hooks.
func (a *admission) admitDebian(ctx context.Context, source io.Reader) error {
	decoded, err := privateTemporary("raes-deb-tree-")
	if err != nil {
		return err
	}
	defer func() { _ = decoded.Close() }()
	errorsFile, err := privateTemporary("raes-deb-errors-")
	if err != nil {
		return err
	}
	defer func() { _ = errorsFile.Close() }()
	packageFile, err := spoolPackage(source)
	if err != nil {
		return err
	}
	defer func() { _ = packageFile.Close() }()
	argv := []string{dpkgDebExecutable, "--fsys-tarfile", "-"}
	if err := runBounded(ctx, argv, packageFile, decoded, errorsFile, processWall, debOutputBytes); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrDecoderFailed
	}
	if _, err := decoded.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := a.admitTar(ctx, tar.NewReader(decoded), true); err != nil {
		return err
	}
	return DrainTrailer(decoded)
}

// spoolPackage copies the package to a private regular file. Some releases of
// the native decoder refuse a package that a pipe supplies.
func spoolPackage(source io.Reader) (*os.File, error) {
	file, err := privateTemporary("raes-deb-package-")
	if err != nil {
		return nil, err
	}
	size, err := io.Copy(file, io.LimitReader(source, debOutputBytes+1))
	if err == nil && size > debOutputBytes {
		err = ErrDecoderFailed
	}
	if err == nil {
		_, err = file.Seek(0, io.SeekStart)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// privateTemporary creates an unlinked temporary file, so no other process can
// open it by name.
func privateTemporary(prefix string) (*os.File, error) {
	file, err := os.CreateTemp("", prefix)
	if err != nil {
		return nil, err
	}
	if err := os.Remove(file.Name()); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// runBounded runs one native child under fixed resource limits with private
// regular output files. It refuses partial results and reaps the whole
// process group.
func runBounded(ctx context.Context, argv []string, stdin io.Reader, stdout, stderr *os.File, wall time.Duration, fileBytes int64) error {
	if wall <= 0 || wall > 60*time.Second || fileBytes <= 0 || fileBytes > debOutputBytes {
		return errors.New("invalid tool budget")
	}
	for _, output := range []*os.File{stdout, stderr} {
		info, err := output.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("tool output requires private files")
		}
	}
	limited := append([]string{"--core=0", "--cpu=30", "--as=2147483648", "--nofile=64", "--fsize=" + strconv.FormatInt(fileBytes, 10), "--"}, argv...)
	run, cancel := context.WithTimeout(ctx, wall)
	defer cancel()
	command := exec.CommandContext(run, prlimitExecutable, limited...) // #nosec G204 -- fixed qualified executables and argv.
	command.Env = []string{"PATH=/usr/bin", "LC_ALL=C", "TZ=UTC"}
	command.Stdin, command.Stdout, command.Stderr = stdin, stdout, stderr
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		return errBoundedTool
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	var err error
	waited := false
	select {
	case err = <-done:
		waited = true
	case <-run.Done():
		err = errBoundedTool
	}
	_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
	if !waited {
		// Reap the killed child; err already holds the refusal.
		err = errors.Join(err, <-done)
	}
	if err != nil || run.Err() != nil {
		return errBoundedTool
	}
	for _, output := range []*os.File{stdout, stderr} {
		info, statErr := output.Stat()
		if statErr != nil || info.Size() >= fileBytes {
			return errBoundedTool
		}
	}
	return nil
}
