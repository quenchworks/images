package smoke

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"
)

// tududiLogin posts an email and password to /api/login with a fresh cookie jar and returns the client and status.
func tududiLogin(base, email, pw string) (*http.Client, int) {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	b, _ := json.Marshal(map[string]string{"email": email, "password": pw})
	r, err := c.Post(base+"/api/login", "application/json", bytes.NewReader(b))
	if err != nil {
		return c, 0
	}
	io.Copy(io.Discard, r.Body)
	r.Body.Close()
	return c, r.StatusCode
}

func init() {
	// Read-only root, nonroot, against the catalog's PostgreSQL. Without a database the image exits. With one: the
	// start script migrates under the DB lock and creates the first user, /api/health passes, /api/version reports
	// the version, the built frontend is served, the user signs in and /api/current_user returns them, a wrong
	// password is refused, and after a restart (migrations again, user-create updating the same user) the user
	// signs in once more.
	register("tududi", func(t *T) {
		const base = "http://127.0.0.1:18203"
		const dbpw = "Smoke-Db-2026"
		const email, pw = "quench@example.com", "Quench-Smoke-2026-pw"
		u := t.User("1001")
		if out, err := docker("run", "--rm", "--read-only", "--tmpfs", "/tmp:rw,mode=1777", t.Image); err == nil {
			t.Fatalf("the image started without a database:\n%s", out)
		}
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db := t.Name("db")
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "POSTGRES_PASSWORD="+dbpw,
			"-e", "POSTGRES_USER=tududi", "-e", "POSTGRES_DB=tududi_db", leantimePostgres)
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.waitFor(60, 2*time.Second, db, "postgres did not become ready", func() bool {
			_, err := docker("exec", "-e", "PGPASSWORD="+dbpw, db, "psql", "-h", "127.0.0.1", "-U", "tududi", "-d", "tududi_db", "-tAc", "select 1")
			return err == nil
		})
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/var/lib/tududi",
			"-p", "127.0.0.1:18203:3002", "-e", "DATABASE_URL=postgres://tududi:" + dbpw + "@db:5432/tududi_db",
			"-e", "TUDUDI_SESSION_SECRET=quench-smoke-secret-0123456789abcdef0123456789", "-e", "COOKIE_SECURE=false",
			"-e", "TUDUDI_USER_EMAIL=" + email, "-e", "TUDUDI_USER_PASSWORD=" + pw}
		start := func(name string) {
			t.Start(name, flags)
			for i := 0; i < 90; i++ {
				if c, _ := Get(base + "/api/health"); c == http.StatusOK {
					return
				}
				time.Sleep(2 * time.Second)
			}
			_, body := Get(base + "/api/health")
			t.Fatalf("tududi /api/health did not pass:\n%s\n%s", body, t.Logs(name))
		}
		name := t.Name("")
		start(name)
		_, v := Get(base + "/api/version")
		t.Contains(v, `"v`+t.Want+`"`, "the version from /api/version (upstream keeps the tag's v)")
		if c, body := Get(base + "/"); c != http.StatusOK || !strings.Contains(body, "<script") {
			t.Fatalf("the frontend answered %d:\n%.400s", c, body)
		}
		c, s := tududiLogin(base, email, pw)
		if s != http.StatusOK {
			t.Fatalf("sign-in answered %d, want 200\n%s", s, t.Logs(name))
		}
		r, err := c.Get(base + "/api/current_user")
		if err != nil {
			t.Fatalf("current_user: %v", err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		t.Contains(string(b), email, "the signed-in user from /api/current_user")
		if _, s := tududiLogin(base, email, "wrong-password-1"); s == http.StatusOK {
			t.Fatalf("a wrong password signed in")
		}
		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		if _, s := tududiLogin(base, email, pw); s != http.StatusOK {
			t.Fatalf("sign-in after a restart answered %d, want 200\n%s", s, t.Logs(again))
		}
		t.Logf("smoke test passed (tududi %s: exits without a database, read-only boot on PostgreSQL with migrations and the first user, health, version, frontend, sign-in with the session, wrong password refused, sign-in after a restart; user %s)", t.Want, u)
	})
}
