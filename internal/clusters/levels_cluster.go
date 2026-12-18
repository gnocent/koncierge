package clusters

import "koncierge/internal/diag"

// clusterLevel is the level of a cluster: the worst of its objects when it was read (lv, computed once per cycle; info
// problems color nothing), mute while its first reading is not done, bad when it cannot be reached or did not start.
func clusterLevel(state string, lv *diag.Levels) diag.Level {
	switch state {
	case StateOK:
		if lv == nil || lv.Cluster.State == "" {
			return diag.Level{State: diag.LevelOK}
		}
		return lv.Cluster
	case StateReading:
		return diag.Level{State: diag.LevelMute, Cause: StateReading}
	case StateFailed:
		return diag.Level{State: diag.LevelBad, Cause: StateFailed}
	}
	return diag.Level{State: diag.LevelBad, Cause: StateUnreachable}
}
