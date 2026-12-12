package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

const zonesPath = "/api/v1/zones/labels"

func zonesEnv(t *testing.T) (*env, string) {
	cfg := authConfig(auth.ModeLocal)
	cfg.SuperAdmins = []string{"root"}
	dir := t.TempDir()
	e := newEnv(t, cfg, Options{DataDir: dir})
	e.addLocal("root", auth.RoleReader)
	e.addLocal("op", auth.RoleOperator)
	return e, dir
}

func TestZoneLabelsRoundTripAndErase(t *testing.T) {
	e, dir := zonesEnv(t)
	c, csrf, _ := e.login("root", testPassword)
	put := func(id, body string) (int, string) {
		rec := e.do(call{method: "PUT", path: zonesPath + "/" + id, body: body, cookie: c, csrf: csrf})
		return rec.Code, rec.Body.String()
	}
	get := func() map[string]ZoneLabel {
		rec := e.do(call{method: "GET", path: zonesPath, cookie: c})
		var out struct{ Labels map[string]ZoneLabel }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
		}
		return out.Labels
	}
	if n := len(get()); n != 0 {
		t.Fatalf("empty store: %d labels", n)
	}
	if code, body := put("AB-12", `{"domain":"socle","state":"garde","decision":"validee","comment":"ok"}`); code != 200 || !strings.Contains(body, `"by":"root"`) || !strings.Contains(body, `"at":"`) {
		t.Fatalf("put: %d %s", code, body)
	}
	if l := get()["AB-12"]; l.Domain != "socle" || l.Comment != "ok" || l.By != "root" || l.At == "" {
		t.Fatalf("read back: %+v", l)
	}
	// The file is read again by a server that starts afterwards.
	if b, err := os.ReadFile(filepath.Join(dir, zonesFile)); err != nil || !strings.Contains(string(b), "AB-12") {
		t.Fatalf("file: %v %s", err, b)
	}
	cfg := authConfig(auth.ModeLocal)
	cfg.SuperAdmins = []string{"root"}
	e2 := newEnv(t, cfg, Options{DataDir: dir})
	e2.addLocal("root", auth.RoleReader)
	c2, _, _ := e2.login("root", testPassword)
	if rec := e2.do(call{method: "GET", path: zonesPath, cookie: c2}); !strings.Contains(rec.Body.String(), "AB-12") {
		t.Fatalf("after reopening: %s", rec.Body.String())
	}
	if code, body := put("AB-12", `{}`); code != 200 || !strings.Contains(body, `"label":null`) {
		t.Fatalf("erase: %d %s", code, body)
	}
	if n := len(get()); n != 0 {
		t.Fatalf("after erase: %d labels", n)
	}
}

func TestZoneLabelsRefuseWhatIsNotInTheLists(t *testing.T) {
	e, _ := zonesEnv(t)
	c, csrf, _ := e.login("root", testPassword)
	for id, body := range map[string]string{
		"AB-12":  `{"domain":"nope"}`,
		"AB-13":  `{"state":"nope"}`,
		"AB-14":  `{"decision":"nope"}`,
		"AB-15":  `{"comment":"` + strings.Repeat("x", 2001) + `"}`,
		"ab-12":  `{"domain":"socle"}`,
		"ABCD-1": `{"domain":"socle"}`,
		"A-1234": `{"domain":"socle"}`,
	} {
		rec := e.do(call{method: "PUT", path: zonesPath + "/" + id, body: body, cookie: c, csrf: csrf})
		if rec.Code != 400 {
			t.Errorf("%s %s: %d %s", id, body[:12], rec.Code, rec.Body.String())
		}
	}
}

// The Super guard answers 404 (as for a path that is not a route) to a session that is not a super administrator.
func TestZoneLabelsAreForSuperAdministratorsOnly(t *testing.T) {
	e, _ := zonesEnv(t)
	c, csrf, _ := e.login("op", testPassword)
	for _, cl := range []call{
		{method: "GET", path: zonesPath, cookie: c},
		{method: "PUT", path: zonesPath + "/AB-1", body: `{"domain":"socle"}`, cookie: c, csrf: csrf},
	} {
		if rec := e.do(cl); rec.Code != 404 {
			t.Errorf("%s: %d", cl.method, rec.Code)
		}
	}
}
