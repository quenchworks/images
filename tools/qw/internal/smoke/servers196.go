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

// karakeepSignUp posts better-auth's email sign-up with a fresh cookie jar; it returns the client, status and body.
func karakeepSignUp(base, email, pw string) (*http.Client, int, string) {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	b, _ := json.Marshal(map[string]string{"name": "Quench Smoke", "email": email, "password": pw})
	req, _ := http.NewRequest("POST", base+"/api/auth/sign-up/email", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	r, err := c.Do(req)
	if err != nil {
		return c, 0, err.Error()
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	return c, r.StatusCode, string(body)
}

func init() {
	// Read-only root, nonroot, as the chart runs it: the bundled migrations, then the web server and the workers
	// side by side on one DATA_DIR volume. Checks: monolith runs, the migrations finish, /api/health passes, the
	// frontend is served, the workers stay up, a user signs up through better-auth and the session names them,
	// and after a web restart the same email is refused (the SQLite database persisted).
	register("karakeep", func(t *T) {
		const base = "http://127.0.0.1:18206"
		const email, pw = "quench@example.com", "Quench-Smoke-2026-pw"
		u := t.User("1001")
		t.Contains(t.RunEntry("/usr/bin/monolith", "--version"), "monolith", "monolith --version")

		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		common := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/data",
			"-e", "NEXTAUTH_SECRET=quench-smoke-secret-0123456789abcdef0123456789", "-e", "NEXTAUTH_URL=" + base}
		if out, err := docker(append(append([]string{"run", "--rm", "-w", "/db_migrations"}, common...), t.Image, "index.js")...); err != nil {
			t.Fatalf("the migrations failed:\n%s", out)
		}
		web := append(append([]string{}, common...), "--tmpfs", "/app/apps/web/.next/cache:rw,uid=1001,gid=1001,mode=0750", "-p", "127.0.0.1:18206:3000")
		start := func(name string) {
			t.Start(name, web)
			for i := 0; i < 90; i++ {
				if c, b := Get(base + "/api/health"); c == http.StatusOK && strings.Contains(b, `"ok"`) {
					return
				}
				time.Sleep(2 * time.Second)
			}
			_, body := Get(base + "/api/health")
			t.Fatalf("karakeep /api/health did not pass:\n%s\n%s", body, t.Logs(name))
		}
		name := t.Name("")
		start(name)
		workers := t.Name("workers")
		t.Start(workers, append(append([]string{}, common...), "-w", "/app/apps/workers"), "dist/index.js")
		if c, body := Get(base + "/signin"); c != http.StatusOK || !strings.Contains(body, "<html") {
			t.Fatalf("the frontend answered %d:\n%.400s", c, body)
		}
		c, s, body := karakeepSignUp(base, email, pw)
		if s != http.StatusOK {
			t.Fatalf("sign-up answered %d:\n%.400s\n%s", s, body, t.Logs(name))
		}
		r, err := c.Get(base + "/api/auth/get-session")
		if err != nil {
			t.Fatalf("get-session: %v", err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		t.Contains(string(b), email, "the signed-up user from /api/auth/get-session")
		time.Sleep(10 * time.Second)
		if st := strings.TrimSpace(t.Docker("inspect", "-f", "{{.State.Running}}", workers)); st != "true" {
			t.Fatalf("the workers exited:\n%s", t.Logs(workers))
		}
		docker("rm", "-f", name)
		start(t.Name("again"))
		if _, s, body := karakeepSignUp(base, email, pw); s == http.StatusOK {
			t.Fatalf("the same email signed up again after a restart (database not kept):\n%.400s", body)
		}
		t.Logf("smoke test passed (karakeep %s: monolith, migrations, read-only web on /data, health, frontend, workers up, better-auth sign-up and session, user kept across a restart; user %s)", t.Want, u)
	})
}
