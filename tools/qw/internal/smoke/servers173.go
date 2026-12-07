package smoke

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

func init() {
	// On a read-only rootfs with our postgresql: the start command migrates and loads the fixtures, the admin logs in
	// through the app API (allauth headless, RS256 JWT signed with the keypair the start command generates on the data volume) with WGER_ADMIN_PASSWORD and a wrong
	// password is refused, the JWT reads the profile and the exercise fixtures, whitenoise serves the hashed CSS and
	// the React bundle, Django serves uploaded media, and a restart keeps the login and the first run's token.
	register("wger", func(t *T) {
		const base = "http://127.0.0.1:18173"
		const dbpw, pw = "smoke-db-pass", "Smoke-Wger-2026!"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		pg := t.Name("pg")
		t.Cleanup(func() { docker("rm", "-f", pg) })
		t.Docker("run", "-d", "--name", pg, "--network", net, "-e", "POSTGRES_PASSWORD="+dbpw, "-e", "POSTGRES_DB=wger", "ghcr.io/quenchworks/images/postgresql:18.7")
		t.waitCount(pg, "ready to accept connections", 2, 60)
		data := t.Name("data")
		t.Docker("volume", "create", data)
		t.Cleanup(func() { docker("volume", "rm", data) })
		env := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-p", "127.0.0.1:18173:8000",
			"-v", data + ":/var/lib/wger",
			"-e", "DJANGO_DB_HOST=" + pg, "-e", "DJANGO_DB_USER=postgres", "-e", "DJANGO_DB_PASSWORD=" + dbpw, "-e", "DJANGO_DB_DATABASE=wger",
			"-e", "SECRET_KEY=quench-smoke-secret-0123456789abcdef", "-e", "SITE_URL=" + base, "-e", "WGER_ADMIN_PASSWORD=" + pw}
		j := map[string]string{"Content-Type": "application/json"}
		login := func(pass string) (int, string) {
			c, b := DoH("POST", base+"/allauth/app/v1/auth/login", `{"username":"admin","password":"`+pass+`"}`, j)
			var r struct {
				Meta struct {
					AccessToken string `json:"access_token"`
				}
			}
			json.Unmarshal([]byte(b), &r)
			return c, r.Meta.AccessToken
		}
		up := func(name string) string {
			t.Start(name, env)
			if v := t.WaitHTTP(base+"/api/v2/version/", 240, name); !strings.Contains(v, t.Want) {
				t.Fatalf("version %s, want %s", v, t.Want)
			}
			c, tok := login(pw)
			if c != http.StatusOK || tok == "" {
				t.Fatalf("admin login with WGER_ADMIN_PASSWORD: %d\n%s", c, t.Logs(name))
			}
			return tok
		}
		name := t.Name("")
		tok := up(name)
		if c, tok := login("adminadmin"); c == http.StatusOK || tok != "" {
			t.Fatalf("the fixture password adminadmin still logs in (%d)", c)
		}
		auth := map[string]string{"Authorization": "Bearer " + tok}
		if c, b := DoH("GET", base+"/api/v2/userprofile/", "", auth); c != http.StatusOK || !strings.Contains(b, `"admin"`) {
			t.Fatalf("userprofile with the JWT: %d %s", c, b[:min(300, len(b))])
		}
		var ex struct{ Count int }
		c, b := DoH("GET", base+"/api/v2/exercise/?limit=1", "", auth)
		if json.Unmarshal([]byte(b), &ex); c != http.StatusOK || ex.Count == 0 {
			t.Fatalf("exercise fixtures: %d %s", c, b[:min(300, len(b))])
		}
		c, page := Get(base + "/en/user/login")
		if c != http.StatusOK {
			t.Fatalf("login page: %d", c)
		}
		for _, re := range []string{`/static/bootstrap-compiled\.[0-9a-f]+\.css`, `/static/node/@wger-project/react-components/build/main\.[0-9a-f]+\.js`} {
			p := regexp.MustCompile(re).FindString(page)
			if p == "" {
				t.Fatalf("login page links no %s", re)
			}
			if c, b := Get(base + p); c != http.StatusOK || len(b) < 1000 {
				t.Fatalf("static %s: %d (%d bytes)", p, c, len(b))
			}
		}
		t.Docker("exec", name, "/usr/src/wger/venv/bin/python", "-c", "open('/var/lib/wger/media/quench-smoke.txt','w').write('quench media')")
		if c, b := Get(base + "/media/quench-smoke.txt"); c != http.StatusOK || b != "quench media" {
			t.Fatalf("uploaded media: %d %q", c, b[:min(200, len(b))])
		}
		docker("rm", "-f", name)
		up(t.Name("again"))
		// the JWT keypair generated on the data volume is reused: a token from the first run still reads the profile
		if c, b := DoH("GET", base+"/api/v2/userprofile/", "", auth); c != http.StatusOK {
			t.Fatalf("first run's JWT after a restart: %d %s", c, b[:min(300, len(b))])
		}
		t.Logf("smoke test passed (wger %s: read-only boot, migrate + fixtures, admin password from the env and adminadmin refused, app JWT login reads profile and exercises, hashed static and the React bundle served, media served, login and JWT kept across a restart; user %s)", t.Want, u)
	})
}
