package assistant

import "koncierge/internal/diag"

// levelOf is the level and the cause that the server served with an object (diag.Levels, computed once per cycle): the
// tools repeat them, they never judge an object themselves. Empty when the route gave none.
func levelOf(l *diag.Level) (state, cause string) {
	if l == nil {
		return "", ""
	}
	return l.State, l.Cause
}

// putLevel adds the level and the cause of an object to an answer.
func putLevel(ans map[string]any, l *diag.Level) {
	if state, cause := levelOf(l); state != "" {
		ans["level"] = state
		if cause != "" {
			ans["cause"] = cause
		}
	}
}

// levelOfRow is levelOf for a row of a list: an ok object says nothing (the lists are bounded in size; the detail of the
// object always says its level, and a row without level is ok).
func levelOfRow(l *diag.Level) (state, cause string) {
	if state, cause = levelOf(l); state == diag.LevelOK {
		return "", ""
	}
	return state, cause
}
