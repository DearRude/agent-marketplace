//go:build !unix && !windows

package harnesscompile

import "github.com/Adyen/agent-marketplace/internal/fsboundary"

const stalePruneSupported = false

func removeStaleFileCandidate(string, StaleFileCandidate, func() error) (bool, error) {
	return false, fsboundary.ErrUnsupportedPlatform
}
