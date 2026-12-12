package config

import (
	"strings"
	"testing"
)

// The exported document is what a start reads: the bootstrap of the file and the settings. What the
// file keeps for a secret written in it is left out, and so is the directory of the file when it
// writes one; it comes back as a document whose sections are those of the settings, as written.
func TestExportDocumentLeavesOutWhatTheFileKeepsForASecret(t *testing.T) {
	secrets := secretsFolder(t)
	file := "server:\n  listen: 127.0.0.1:1\n  secrets_dir: " + secrets + "\nauth:\n  mode: ldap\n  super_admins: [alice]\n" +
		"  ldap:\n    url: ldaps://ldap.example:636\n    bind_dn: cn=k\n    bind_password: the-inline-secret\n    user_base_dn: ou=p\n    operator_groups: [cn=o]\n" +
		"alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [o@x], password: another-inline-secret}\n"
	settings := "teams:\n  - name: payments   # as written\n    topics: ['^p']\n"
	text, omitted, err := ExportDocument(file, settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(omitted, ",") != "auth.ldap,alerts" {
		t.Errorf("omitted %v", omitted)
	}
	for _, out := range []string{"inline-secret", "bind_dn", "smtp", "ldaps"} {
		if strings.Contains(text, out) {
			t.Errorf("%q is in the export:\n%s", out, text)
		}
	}
	for _, in := range []string{"super_admins: [alice]", "secrets_dir", "payments   # as written"} {
		if !strings.Contains(text, in) {
			t.Errorf("%q is not in the export:\n%s", in, text)
		}
	}
	// Read back: the bootstrap is set aside, the sections are those that were exported.
	ext, err := ExtractSettings(text)
	if err != nil || ext.Text != settings || strings.Join(ext.Ignored, ",") != "server,auth" || len(ext.HeldBack) != 0 {
		t.Errorf("%v %+v", err, ext)
	}
	// With the directory in the settings, it is put in auth, and what the file wrote of it is gone.
	ldap := "auth:\n  ldap:\n    url: ldaps://db.example:636\n    bind_dn: cn=db\n    bind_password_file: " + secrets + "/ldap.pw\n    user_base_dn: ou=p\n    operator_groups: [cn=o]\n"
	text, omitted, err = ExportDocument(file, settings+ldap)
	if err != nil || strings.Join(omitted, ",") != "alerts" || !strings.Contains(text, "db.example") || strings.Contains(text, "inline-secret") || strings.Contains(text, "cn=k") {
		t.Errorf("%v %v\n%s", err, omitted, text)
	}
	ext, err = ExtractSettings(text)
	if err != nil || strings.Join(ext.Sections, ",") != "auth.ldap,teams" {
		t.Errorf("%v %+v", err, ext)
	}
	// An installation with no file section and nothing saved.
	if text, omitted, err = ExportDocument("server:\n  listen: 127.0.0.1:1\n", ""); err != nil || len(omitted) != 0 || !strings.Contains(text, "listen") {
		t.Errorf("%v %v %q", err, omitted, text)
	}
}

func TestSettingsCounts(t *testing.T) {
	got := SettingsCounts("teams:\n  - {name: a, topics: ['^a']}\n  - {name: b, topics: ['^b']}\nclusters:\n  - {id: x, sim: small}\nmasking:\n  rules:\n    - {name: r, topics: ['*'], fields: [value], method: redact}\n")
	if got["teams"] != 2 || got["clusters"] != 1 || got["masking"] != 1 {
		t.Errorf("%v", got)
	}
	if got := SettingsCounts("teams: [not a team"); len(got) != 0 {
		t.Errorf("%v", got)
	}
}
