//go:build !darwin

package snapshot

// NewAPFSEngine falls back to FallbackEngine on non-darwin platforms so
// cross-platform callers can compile cleanly.
func NewAPFSEngine(baseDir string) Engine {
	return NewFallbackEngine(baseDir)
}
