//go:build windows

package harnesscompile

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"

	"github.com/Adyen/agent-marketplace/internal/fsboundary"
)

const stalePruneSupported = true

// removeStaleFileCandidate removes a stale output through a captured parent
// directory: the candidate is renamed into a reserved quarantine name, verified
// there, and only then deleted. If it changed in between, it is restored under
// its own name when that name is still free, or else preserved in quarantine.
func removeStaleFileCandidate(path string, candidate StaleFileCandidate, beforeRename func() error) (removed bool, err error) {
	unchanged, err := RevalidateStaleFileCandidate(path, candidate)
	if err != nil {
		return false, err
	}
	if !unchanged {
		return false, fmt.Errorf("%w: %s", ErrStalePruneConflict, candidate.Path)
	}

	parentPath := filepath.Dir(path)
	absoluteParent, err := filepath.Abs(parentPath)
	if err != nil {
		return false, fmt.Errorf("resolve stale candidate parent: %w", err)
	}
	parent, err := fsboundary.OpenDir(absoluteParent)
	if err != nil {
		return false, fmt.Errorf("open stale candidate parent: %w", err)
	}
	defer func() {
		if closeErr := parent.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if err := verifyStaleParent(parent, candidate, parentPath); err != nil {
		return false, err
	}

	quarantine, reserved, err := createStaleQuarantine(parent)
	if quarantine == "" {
		return false, err
	}
	quarantineActive := true
	defer func() {
		if !quarantineActive {
			return
		}
		matches, inspectErr := staleCandidateFileMatches(parent, quarantine, reserved)
		if errors.Is(inspectErr, fs.ErrNotExist) {
			return
		}
		if inspectErr != nil || !matches {
			err = errors.Join(err, ErrStalePruneConflict, inspectErr)
			return
		}
		if removeErr := parent.Unlink(quarantine); removeErr != nil {
			err = errors.Join(err, removeErr)
		}
	}()
	if err != nil {
		return false, err
	}
	if beforeRename != nil {
		if err := beforeRename(); err != nil {
			return false, err
		}
	}
	slog.Debug("SDK stale payload ready for quarantine", "path", path, "phase", "sdk-stale-quarantine")
	matchesReservation, inspectErr := staleCandidateFileMatches(parent, quarantine, reserved)
	if inspectErr != nil || !matchesReservation {
		return false, errors.Join(ErrStalePruneConflict, inspectErr)
	}
	if err := parent.Rename(filepath.Base(path), quarantine); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("quarantine stale candidate %q: %w", candidate.Path, err)
	}

	quarantined, statErr := quarantineIdentity(parent, quarantine)
	if statErr != nil {
		quarantineActive = false
		return false, errors.Join(ErrStalePruneConflict, statErr)
	}
	matches, verifyErr := staleCandidateFileMatches(parent, quarantine, candidate)
	if verifyErr == nil && matches {
		slog.Debug("SDK stale quarantine payload verified for removal", "path", filepath.Join(parentPath, quarantine), "phase", "sdk-stale-quarantine-remove")
		matches, verifyErr = staleCandidateFileMatches(parent, quarantine, candidate)
		if verifyErr != nil || !matches {
			quarantineActive = false
			return false, errors.Join(ErrStalePruneConflict, verifyErr)
		}
		if err := parent.Unlink(quarantine); err != nil {
			quarantineActive = false
			return false, fmt.Errorf("remove quarantined stale candidate %q: %w", candidate.Path, err)
		}
		quarantineActive = false
		return true, nil
	}

	conflict := fmt.Errorf("%w: %s", ErrStalePruneConflict, candidate.Path)
	if verifyErr != nil {
		conflict = errors.Join(conflict, verifyErr)
	}
	slog.Debug("SDK stale quarantine payload refused before restoration", "path", filepath.Join(parentPath, quarantine), "phase", "sdk-stale-quarantine-restore")
	if restoreErr := restoreStaleQuarantine(parent, quarantine, filepath.Base(path), quarantined); restoreErr != nil {
		quarantineActive = false
		return false, errors.Join(conflict, fmt.Errorf("stale candidate %q preserved in quarantine %q: %w", candidate.Path, quarantine, restoreErr))
	}
	quarantineActive = false
	return false, conflict
}

func verifyStaleParent(parent *fsboundary.Dir, candidate StaleFileCandidate, parentPath string) error {
	var expected *staleParentSnapshot
	for i := range candidate.parents {
		if candidate.parents[i].path == parentPath {
			expected = &candidate.parents[i]
			break
		}
	}
	if expected == nil || !parent.Identity().Mode.IsDir() || !parent.Identity().SameObject(expected.id) {
		return fmt.Errorf("%w: stale candidate parent changed", ErrStalePruneConflict)
	}
	return nil
}

func createStaleQuarantine(parent *fsboundary.Dir) (string, StaleFileCandidate, error) {
	file, name, err := parent.CreateTemp(".agent-marketplace-stale-*")
	if err != nil {
		return "", StaleFileCandidate{}, fmt.Errorf("create stale quarantine: %w", err)
	}
	info, inspectErr := file.Stat()
	id, idErr := fsboundary.FileIdentity(file)
	if closeErr := file.Close(); closeErr != nil {
		inspectErr = errors.Join(inspectErr, closeErr)
	}
	if inspectErr != nil || idErr != nil {
		return name, StaleFileCandidate{}, errors.Join(inspectErr, idErr)
	}
	return name, StaleFileCandidate{Info: info, id: id, Digest: sha256.Sum256(nil)}, nil
}

func quarantineIdentity(parent *fsboundary.Dir, name string) (id fsboundary.Identity, err error) {
	file, _, err := parent.OpenFile(name)
	if err != nil {
		return fsboundary.Identity{}, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	return fsboundary.FileIdentity(file)
}

func staleCandidateFileMatches(parent *fsboundary.Dir, name string, candidate StaleFileCandidate) (matches bool, err error) {
	file, id, err := parent.OpenFile(name)
	if err != nil {
		return false, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if !id.Mode.IsRegular() || !id.SameObject(candidate.id) {
		return false, nil
	}
	digest, err := digestOpenFile(file, id)
	if err != nil {
		return false, err
	}
	return digest == candidate.Digest, nil
}

func restoreStaleQuarantine(parent *fsboundary.Dir, quarantine, destination string, expected fsboundary.Identity) error {
	current, err := quarantineIdentity(parent, quarantine)
	if err != nil {
		return err
	}
	if !current.SameState(expected) {
		return fsboundary.ErrGenerationConflict
	}
	if err := parent.RenameNoReplace(quarantine, destination); err != nil {
		return err
	}
	slog.Debug("SDK observed quarantine generation restored", "path", quarantine, "phase", "sdk-stale-quarantine-restore-linked")
	return nil
}
