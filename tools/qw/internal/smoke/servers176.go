package smoke

import (
	"net/http"
	"strings"
)

func init() {
	// On a read-only rootfs with only /data writable: the server reports the built version, serves the
	// web UI from /public on 9000 and a self-signed HTTPS listener on 9443. The first admin is created
	// only with the setup token printed at startup, and only once; the admin signs in for a JWT (a
	// wrong password is refused), the API refuses a call without it, and a tag survives a restart.
	register("portainer", func(t *T) {
		const base = "http://127.0.0.1:18176"
		const pw = "Smoke-Portainer-2026!"
		u := t.User("1001")
		data := t.Name("data")
		t.Docker("volume", "create", data)
		t.Cleanup(func() { docker("volume", "rm", data) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777",
			"-p", "127.0.0.1:18176:9000", "-p", "127.0.0.1:18177:9443", "-v", data + ":/data"}
		up := func(name string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/api/system/status", 120, name)
		}
		json := map[string]string{"Content-Type": "application/json"}
		auth := func(jwt string) map[string]string {
			return map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + jwt}
		}
		login := func(pass string) (int, string) {
			return DoH("POST", base+"/api/auth", `{"Username":"admin","Password":"`+pass+`"}`, json)
		}
		name := t.Name("")
		up(name)
		_, st := Get(base + "/api/system/status")
		if v := t.Match(st, `"Version":"([^"]+)"`, "status version"); t.Want != "" && v != t.Want {
			t.Fatalf("server reports %s, want %s", v, t.Want)
		}
		if _, ui := Get(base + "/"); !strings.Contains(ui, "<title>Portainer</title>") {
			t.Fatalf("web UI not served from /public: %.300s", ui)
		}
		req, _ := http.NewRequest("GET", "https://127.0.0.1:18177/api/system/status", nil)
		if c, b := insecureDo(req); c != http.StatusOK {
			t.Fatalf("HTTPS listener on 9443: %d %.200s", c, b)
		}
		admin := `{"Username":"admin","Password":"` + pw + `"}`
		if c, _ := DoH("POST", base+"/api/users/admin/init", admin, json); c == http.StatusOK {
			t.Fatalf("admin init succeeded without the setup token")
		}
		setup := map[string]string{"Content-Type": "application/json",
			"X-Setup-Token": t.Match(t.Logs(name), `setup_token=([0-9a-f]+)`, "setup token in the logs")}
		if c, b := DoH("POST", base+"/api/users/admin/init", admin, setup); c != http.StatusOK {
			t.Fatalf("admin init: %d %s\n%s", c, b, t.Logs(name))
		}
		if c, _ := DoH("POST", base+"/api/users/admin/init", strings.Replace(admin, "admin", "mallory", 1), setup); c == http.StatusOK {
			t.Fatalf("a second initial admin was created")
		}
		if c, _ := login("not-the-password-at-all"); c == http.StatusOK {
			t.Fatalf("a wrong password signed in")
		}
		c, b := login(pw)
		if c != http.StatusOK {
			t.Fatalf("admin sign-in: %d %s", c, b)
		}
		jwt := t.Match(b, `"jwt":"([^"]+)"`, "jwt")
		if c, _ := DoH("GET", base+"/api/users/me", "", json); c != http.StatusUnauthorized {
			t.Fatalf("/api/users/me without a token: %d, want 401", c)
		}
		if _, me := DoH("GET", base+"/api/users/me", "", auth(jwt)); !strings.Contains(me, `"Username":"admin"`) {
			t.Fatalf("/api/users/me: %s", me)
		}
		if c, b := DoH("POST", base+"/api/tags", `{"Name":"quench-smoke"}`, auth(jwt)); c != http.StatusOK {
			t.Fatalf("create tag: %d %s", c, b)
		}
		docker("rm", "-f", name)
		up(t.Name("again"))
		c, b = login(pw)
		if c != http.StatusOK {
			t.Fatalf("admin sign-in after a restart: %d %s", c, b)
		}
		if _, tags := DoH("GET", base+"/api/tags", "", auth(t.Match(b, `"jwt":"([^"]+)"`, "jwt"))); !strings.Contains(tags, "quench-smoke") {
			t.Fatalf("tag lost after a restart: %s", tags)
		}
		t.Logf("smoke test passed (portainer %s: read-only boot, UI on 9000 and HTTPS on 9443; first admin only with the startup setup token and only once, JWT sign-in (wrong password refused, no token 401); a tag survives a restart; user %s)", t.Want, u)
	})
}
