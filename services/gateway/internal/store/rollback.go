package store

// PreviousRolledBackVersion returns the newest rolled-back version older than current.
// A nil result means the route should have no active transform.
func PreviousRolledBackVersion(current int32, rolledBack []int32) *int32 {
	var best *int32
	for _, version := range rolledBack {
		if version < current && (best == nil || version > *best) {
			value := version
			best = &value
		}
	}
	return best
}
