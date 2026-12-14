package smoke

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func init() {
	register("dawarich", func(t *T) {
		const b = "http://127.0.0.1:13000"
		u := t.User("1001")
		net_, db, kv, name, worker := t.Name("net"), t.Name("db"), t.Name("kv"), t.Name(""), t.Name("worker")
		t.Docker("network", "create", net_)
		t.Cleanup(func() { docker("network", "rm", net_) })
		t.Cleanup(func() { docker("rm", "-f", db, kv, worker) })
		t.Docker("run", "-d", "--name", db, "--network", net_, "--network-alias", "db", "-e", "POSTGRES_PASSWORD=dbpw", "-e", "POSTGRES_DB=dawarich",
			envOr("POSTGIS_IMAGE", "ghcr.io/quenchworks/images/postgis:18.7"))
		t.Docker("run", "-d", "--name", kv, "--network", net_, "--network-alias", "kv", envOr("VALKEY_IMAGE", "ghcr.io/quenchworks/images/valkey:9.1.3"), "--requirepass", "kvpw")
		const admin, pass = "admin@example.com", "quench-smoke-pw"
		env := []string{"--network", net_, "--read-only", "--tmpfs", "/tmp:rw,mode=1777",
			"--tmpfs", "/opt/dawarich/storage:rw,uid=1001,gid=1001",
			"-e", "DATABASE_HOST=db", "-e", "DATABASE_USERNAME=postgres", "-e", "DATABASE_PASSWORD=dbpw", "-e", "DATABASE_NAME=dawarich",
			"-e", "REDIS_URL=redis://:kvpw@kv:6379", "-e", "SECRET_KEY_BASE=" + strings.Repeat("ab", 64),
			"-e", "APPLICATION_HOSTS=127.0.0.1,localhost", "-e", "ADMIN_EMAIL=" + admin, "-e", "ADMIN_PASSWORD=" + pass}
		t.Start(name, append(append([]string{}, env...), "-p", "127.0.0.1:13000:3000"))
		t.waitFor(150, 2*time.Second, name, "the web server never answered /api/v1/ready", func() bool {
			if s := t.Docker("inspect", "-f", "{{.State.Status}}", name); s != "running" {
				t.Fatalf("container died during startup\n%s", t.Logs(name))
			}
			code, _ := Get(b + "/api/v1/ready")
			return code == http.StatusOK
		})
		_, health := Get(b + "/api/v1/health")
		t.Contains(health, `"status":"ok"`, "health")
		// sidekiq from the same image reaches Redis and stays up
		t.Docker(append(append([]string{"run", "-d", "--name", worker}, env...), t.Image, "sidekiq")...)
		time.Sleep(15 * time.Second)
		if s := t.Docker("inspect", "-f", "{{.State.Status}}", worker); s != "running" {
			t.Fatalf("sidekiq exited\n%s", t.Logs(worker))
		}
		signIn := func(email, pw string) (bool, string) {
			jar, _ := cookiejar.New(nil)
			c := &http.Client{Jar: jar, Timeout: 20 * time.Second}
			r, err := c.Get(b + "/users/sign_in")
			if err != nil {
				t.Fatalf("sign-in page: %v", err)
			}
			page, _ := io.ReadAll(r.Body)
			r.Body.Close()
			m := regexp.MustCompile(`name="authenticity_token" value="([^"]+)"`).FindSubmatch(page)
			if m == nil {
				t.Fatalf("no CSRF token on /users/sign_in:\n%.600s", page)
			}
			r, err = c.PostForm(b+"/users/sign_in", url.Values{"authenticity_token": {string(m[1])}, "user[email]": {email}, "user[password]": {pw}})
			if err != nil {
				t.Fatalf("sign in: %v", err)
			}
			body, _ := io.ReadAll(r.Body)
			r.Body.Close()
			return !strings.HasSuffix(r.Request.URL.Path, "/users/sign_in"), string(body)
		}
		if ok, _ := signIn(admin, "wrong-password"); ok {
			t.Fatalf("a wrong password signed in")
		}
		// the image never creates upstream's demo admin
		if ok, _ := signIn("demo@dawarich.app", "safepassword"); ok {
			t.Fatalf("the demo account demo@dawarich.app / safepassword exists")
		}
		if ok, body := signIn(admin, pass); !ok {
			t.Fatalf("admin sign-in failed\n%.600s\n%s", body, t.Logs(name))
		}
		// the seeds loaded the country boundaries through rgeo and PostGIS
		out, err := docker("exec", "-e", "PGPASSWORD=dbpw", db, "psql", "-h", "/var/run/postgresql", "-U", "postgres", "-d", "dawarich", "-qtAc",
			"select count(*) > 100, bool_and(st_isvalid(geom)) from countries")
		if err != nil || lastLine(out) != "t|t" {
			t.Fatalf("countries seed in PostGIS: %q %v", out, err)
		}
		t.Logf("smoke test passed (migrations and seeds on PostGIS, health and readiness with Redis, sidekiq up, admin sign-in, no demo account, read-only rootfs, uid %s)", u)
	})
}
