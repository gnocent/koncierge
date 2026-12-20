package main

import (
	"fmt"
	"io"
	"slices"

	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// checkSuper says, in mode local or ldap, that nobody can reach the settings when auth.super_admins
// names nobody: the super administrators are the accounts named there and nobody else. Mode none,
// where nobody is told apart and so there is none, is left unsaid: with no auth section it is the
// default, and the output of check for such a file is fixed (check_v10.golden). It says nothing
// when -cluster asks for one cluster only.
//
// In mode ldap it also says when auth.super_admins does not name admin: the rescue account (the local
// admin, opened by the variable KONCIERGE_BOOTSTRAP_PASSWORD) is a super administrator only when the file
// names it, and cannot repair the directory or the settings otherwise. A note, not an error: the rescue
// is not meant to be open all the time.
func checkSuper(a config.Auth, only string, w io.Writer) {
	if only != "" {
		return
	}
	if a.Mode != auth.ModeNone && len(a.SuperAdmins) == 0 {
		fmt.Fprintln(w, "note: auth.super_admins names no account: there is no super administrator and no screen of the settings")
	}
	if (a.Mode == auth.ModeLDAP || a.Mode == auth.ModeOIDC) && !slices.Contains(a.SuperAdmins, auth.RescueName) {
		fmt.Fprintf(w, "note: auth.mode is %s and auth.super_admins does not name %s: the rescue account (%s, opened by the variable KONCIERGE_BOOTSTRAP_PASSWORD) "+
			"cannot repair the directory or the settings; add %s to auth.super_admins if it must\n", a.Mode, auth.RescueName, auth.RescueName, auth.RescueName)
	}
}
