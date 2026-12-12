package alerts

// LinkWindow gives the window (ms) in which an alert that opens or grows is linked to a root first opened at opened.
func LinkWindow(opened int64) (from, to int64) {
	return opened - linkBefore.Milliseconds(), opened + linkAfter.Milliseconds()
}
