package smoke

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

func init() {
	// Against the catalog's MongoDB (a one-member replica set, which Appsmith's transactions need) and
	// Valkey, on a read-only root with the stacks volume: Caddy serves the editor with its env
	// templates filled, the Java server and RTS come up behind it, the first super user is created
	// once (a second is refused), signs in with the password (a wrong one is refused) and reads
	// itself back. A restart keeps the user and the generated encryption keys.
	register("appsmith", func(t *T) {
		const base = "http://127.0.0.1:18178"
		const pw = "Smoke-Appsmith-2026!"
		const email = "admin@example.com"
		u := t.User("1001")
		mongo := envOr("MONGO_IMAGE", "ghcr.io/quenchworks/images/mongodb:8.0.38")
		net, db, kv := t.Name("net"), t.Name("db"), t.Name("kv")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "--read-only",
			"--tmpfs", "/data:rw,mode=1777,exec", mongo, "--replSet", "rs0")
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Docker("run", "-d", "--name", kv, "--network", net, "--network-alias", "kv", "ghcr.io/quenchworks/images/valkey:9.1.3", "--requirepass", "kv-smoke-pass")
		t.Cleanup(func() { docker("rm", "-f", kv) })
		t.waitFor(60, 2*time.Second, db, "the replica set never initiated", func() bool {
			out, _ := docker("exec", "-e", "HOME=/data/log", db, "mongosh", "--quiet", "--eval",
				`try { rs.status().ok } catch (e) { rs.initiate({_id: "rs0", members: [{_id: 0, host: "db:27017"}]}).ok }`)
			return strings.TrimSpace(out) == "1"
		})
		vol := t.Name("stacks")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		flags := []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/appsmith-stacks",
			"-p", "127.0.0.1:18178:8000", "-e", "APPSMITH_DB_URL=mongodb://db:27017/appsmith?replicaSet=rs0",
			"-e", "APPSMITH_REDIS_URL=redis://:kv-smoke-pass@kv:6379", "-e", "APPSMITH_DISABLE_TELEMETRY=true"}
		up := func(name string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/api/v1/health", 300, name)
		}
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar, Timeout: 60 * time.Second, Transport: noKeepAlive(),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		do := func(method, path string, form url.Values) (int, string, string) {
			var body *strings.Reader
			if form != nil {
				body = strings.NewReader(form.Encode())
			} else {
				body = strings.NewReader("")
			}
			req, _ := http.NewRequest(method, base+path, body)
			req.Header.Set("X-Requested-By", "Appsmith")
			req.Header.Set("Origin", base)
			if form != nil {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			r, err := cl.Do(req)
			if err != nil {
				return 0, err.Error(), ""
			}
			defer r.Body.Close()
			b := new(strings.Builder)
			buf := make([]byte, 32<<10)
			for {
				n, err := r.Body.Read(buf)
				b.Write(buf[:n])
				if err != nil {
					break
				}
			}
			return r.StatusCode, b.String(), r.Header.Get("Location")
		}
		me := func() string { _, b, _ := do("GET", "/api/v1/users/me", nil); return b }
		// /api/v1/health answers before the startup tasks finish; the API says "not ready" until then
		ready := func() {
			for i := 0; i < 60 && strings.Contains(me(), "not ready"); i++ {
				time.Sleep(2 * time.Second)
			}
		}
		login := func(pass string) bool {
			jar, _ = cookiejar.New(nil)
			cl.Jar = jar
			do("POST", "/api/v1/login", url.Values{"username": {email}, "password": {pass}})
			return strings.Contains(me(), `"email":"`+email+`"`)
		}

		name := t.Name("")
		up(name)
		ready()
		if _, ui, _ := do("GET", "/", nil); !strings.Contains(ui, "<title>Appsmith</title>") || strings.Contains(ui, `{{env "`) {
			t.Fatalf("editor index.html not served or its env templates not filled: %.300s", ui)
		}
		super := url.Values{"name": {"Quench Admin"}, "email": {email}, "password": {pw},
			"allowCollectingAnonymousData": {"false"}, "signupForNewsletter": {"false"}}
		if c, b, loc := do("POST", "/api/v1/users/super", super); c >= 400 || strings.Contains(loc, "error") {
			t.Fatalf("super user signup: %d %s %s\n%s", c, loc, b, t.Logs(name))
		}
		super.Set("email", "mallory@example.com")
		if c, _, loc := do("POST", "/api/v1/users/super", super); c < 400 && !strings.Contains(loc, "error") {
			t.Fatalf("a second super user was created (%d %s)", c, loc)
		}
		if login("not-the-password") {
			t.Fatalf("a wrong password signed in")
		}
		if !login(pw) {
			t.Fatalf("super user sign-in failed: %s\n%s", me(), t.Logs(name))
		}
		docker("rm", "-f", name)
		up(t.Name("again"))
		ready()
		if !login(pw) {
			t.Fatalf("super user lost after a restart: %s", me())
		}
		t.Logf("smoke test passed (appsmith %s: read-only boot of Caddy, RTS and the Java server against a MongoDB replica set and Valkey; editor env templates filled; first super user created once, password sign-in (wrong one refused); kept across a restart; user %s)", t.Want, u)
	})
}
