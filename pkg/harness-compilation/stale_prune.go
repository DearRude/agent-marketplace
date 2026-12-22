package harnesscompile

import (
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/Adyen/agent-marketplace/internal/fsboundary"
)

// ErrStalePruneConflict reports that a stale output changed after it was
// selected for pruning. The changed path is intentionally preserved.
var ErrStalePruneConflict = errors.New("stale output changed during pruning")

// StaleFileCandidate is the no-follow identity snapshot captured when sync
// discovers an output that is not in the desired artifact set. Consumers that
// publish in a later transaction must pass these candidates back to
// RevalidateStaleFileCandidate before removing them.
type StaleFileCandidate struct {
	Path   string
	Info   fs.FileInfo
	Digest [sha256.Size]byte
	// id is the object identity read from a handle when discovery admitted the
	// candidate. Identity comparisons use it instead of os.SameFile: on Windows
	// a path-based FileInfo carries no comparable file ID.
	id      fsboundary.Identity
	parents []staleParentSnapshot
}

type staleParentSnapshot struct {
	path string
	info fs.FileInfo
	id   fsboundary.Identity
}

// staleParentsUnchanged reports whether every captured parent directory is still
// the directory object that discovery admitted. Each identity is read from a
// handle at check time and compared by value.
func staleParentsUnchanged(parents []staleParentSnapshot) (bool, error) {
	for _, parent := range parents {
		current, err := fsboundary.LstatIdentity(parent.path)
		if err != nil {
			if os.IsNotExist(err) {
				return false, nil
			}
			return false, err
		}
		if !current.Mode.IsDir() || current.Mode&os.ModeSymlink != 0 || !current.SameObject(parent.id) {
			return false, nil
		}
	}
	return true, nil
}

// RevalidateStaleFileCandidate checks the candidate's inode, parent
// components, and bytes without following a symlink. It returns false when
// the path or any parent disappeared or changed; callers must preserve it.
func RevalidateStaleFileCandidate(path string, candidate StaleFileCandidate) (bool, error) {
	parentsOK, err := staleParentsUnchanged(candidate.parents)
	if err != nil || !parentsOK {
		return false, err
	}
	current, err := fsboundary.LstatIdentity(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if !candidate.id.Mode.IsRegular() || !current.Mode.IsRegular() || !current.SameObject(candidate.id) {
		return false, nil
	}
	digest, err := digestNoFollow(path, candidate.id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, fsboundary.ErrGenerationConflict) {
			return false, nil
		}
		return false, err
	}
	if digest != candidate.Digest {
		return false, nil
	}
	after, err := fsboundary.LstatIdentity(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	parentsOK, err = staleParentsUnchanged(candidate.parents)
	if err != nil || !parentsOK {
		return false, err
	}
	return after.Mode.IsRegular() && after.SameObject(current), nil
}

func digestOpenFile(file *os.File, expected fsboundary.Identity) ([sha256.Size]byte, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return [sha256.Size]byte{}, err
	}
	before, err := fsboundary.FileIdentity(file)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	if !before.Mode.IsRegular() || before.Links != 1 {
		return [sha256.Size]byte{}, fsboundary.ErrUnsafeFile
	}
	if !before.SameState(expected) {
		return [sha256.Size]byte{}, fsboundary.ErrGenerationConflict
	}
	data, identity, err := fsboundary.ReadFile(file, expected.Size)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	if !identity.SameState(before) {
		return [sha256.Size]byte{}, fsboundary.ErrGenerationConflict
	}
	return sha256.Sum256(data), nil
}

func digestNoFollow(path string, expected fsboundary.Identity) (digest [sha256.Size]byte, err error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return digest, err
	}
	root, err := fsboundary.OpenDir(filepath.Dir(absolute))
	if err != nil {
		return digest, err
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	return digestCapturedNoFollow(root, filepath.Base(absolute), path, expected)
}

func digestCapturedNoFollow(parent *fsboundary.Dir, name, path string, expected fsboundary.Identity) (digest [sha256.Size]byte, err error) {
	file, opened, err := parent.OpenFile(name)
	if err != nil {
		return digest, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if !opened.SameState(expected) {
		return digest, fsboundary.ErrGenerationConflict
	}
	slog.Debug("SDK stale payload admitted", "path", path, "phase", "sdk-stale-read")
	return digestOpenFile(file, expected)
}
