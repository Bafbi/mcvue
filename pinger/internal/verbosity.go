package pinger

import "fmt"

// Console verbosity bounds. The default shows errors only.
const (
	VerbosityDefault = 1
	VerbosityMin     = 0
	VerbosityMax     = 4
)

// ValidateVerbosity reports whether v is a supported console verbosity level
// (0 = silent, 1 = errors, 2 = warnings, 3 = info, 4 = debug).
func ValidateVerbosity(v int) error {
	if v < VerbosityMin || v > VerbosityMax {
		return fmt.Errorf("invalid verbosity level %d: must be between %d and %d", v, VerbosityMin, VerbosityMax)
	}
	return nil
}
