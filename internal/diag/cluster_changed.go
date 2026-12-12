package diag

// ClusterChangeInfo says which ids the problem cluster_changed tells apart: the one the history keeps and the one
// the address answers with now.
type ClusterChangeInfo struct {
	Expected string `json:"expected"`
	Received string `json:"received"`
}

// ClusterChangedIssue is the problem cluster_changed. It is severe: nothing of the cluster is recorded nor
// changed while it lasts. since is the date (Unix ms) of the first reading that carried the other id.
func ClusterChangedIssue(expected, received string, since int64) Issue {
	return Issue{
		ID: KindClusterChanged, Kind: KindClusterChanged, Severity: Severe, Since: since,
		ClusterChange: &ClusterChangeInfo{Expected: expected, Received: received},
	}
}
