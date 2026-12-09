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

var hortusCSRF = regexp.MustCompile(`name="csrf_token" value="([^"]+)"`)

// hortusLogin signs in through the /auth form and reports the status of / afterwards (200 only when signed in;
// a failed login lands back on /auth).
func hortusLogin(base, email, pass string) int {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get(base + "/auth")
	if err != nil {
		return 0
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	m := hortusCSRF.FindStringSubmatch(string(b))
	if m == nil {
		return -1
	}
	r, err = c.PostForm(base+"/login", url.Values{"email": {email}, "password": {pass}, "csrf_token": {m[1]}})
	if err != nil {
		return 0
	}
	r.Body.Close()
	r, err = c.Get(base + "/")
	if err != nil {
		return 0
	}
	r.Body.Close()
	return r.StatusCode
}

func init() {
	// Read-only root, nonroot, against MariaDB: the init writes .env, migrates a fresh database, creates the settings
	// row and the admin from the environment, and serves the login page; the admin signs in, a wrong password does not,
	// and after a restart on the same volume the upgrade path runs and the admin still signs in.
	register("hortusfox", func(t *T) {
		const base = "http://127.0.0.1:18199"
		const dbpw = "Smoke-Db-2026"
		const pw = "Smoke-Admin-2026"
		const email = "admin@quench-works.com"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db := t.Name("db")
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "MARIADB_ROOT_PASSWORD="+dbpw,
			"-e", "MARIADB_DATABASE=hortusfox", "-e", "MARIADB_USER=hortusfox", "-e", "MARIADB_PASSWORD="+dbpw, snipeMariaDB)
		t.Cleanup(func() { docker("rm", "-f", db) })
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/var/lib/hortusfox",
			"-p", "127.0.0.1:18199:8080", "-e", "DB_HOST=db", "-e", "DB_DATABASE=hortusfox", "-e", "DB_USERNAME=hortusfox",
			"-e", "DB_PASSWORD=" + dbpw, "-e", "APP_ADMIN_EMAIL=" + email, "-e", "APP_ADMIN_PASSWORD=" + pw}
		start := func(name string) {
			t.Start(name, flags)
			for i := 0; i < 150; i++ {
				if c, body := Get(base + "/auth"); c == http.StatusOK && strings.Contains(body, "csrf_token") {
					return
				}
				time.Sleep(2 * time.Second)
			}
			t.Fatalf("hortusfox did not serve /auth:\n%s", t.Logs(name))
		}
		name := t.Name("")
		start(name)
		if c := hortusLogin(base, email, "wrong-password-1"); c == http.StatusOK {
			t.Fatalf("a wrong password signed in")
		}
		if c := hortusLogin(base, email, pw); c != http.StatusOK {
			t.Fatalf("admin sign-in failed (/ answered %d)\n%s", c, t.Logs(name))
		}
		if c, _ := Get(base + "/js/app.js"); c != http.StatusOK {
			t.Fatalf("the rebuilt JS bundle is not served: %d", c)
		}
		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		if c := hortusLogin(base, email, pw); c != http.StatusOK {
			t.Fatalf("admin sign-in after a restart failed (/ answered %d)\n%s", c, t.Logs(again))
		}
		t.Logf("smoke test passed (hortusfox %s: read-only boot against MariaDB, fresh migrations, settings and admin created, admin signs in, wrong password refused, JS bundle served, upgrade path and account kept across a restart; user %s)", t.Want, u)
	})
}
