package diag

// KindLeadershipAway is the problem of leaders that a demotion of leaders (placement.leaders with away) still has to take off the
// brokers it set aside, or that it could not take: information, with the demotions still open as objects (clusters/leadership_issue.go).
// It is not notified by default: a demotion before a restart is the operator's own work.
const KindLeadershipAway = "leadership_away"
