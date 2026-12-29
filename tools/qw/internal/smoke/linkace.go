package smoke

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs with storage on a volume (SQLite): no start without a first admin; with one, the setup
	// pages are closed from the first answer on, a wrong password is refused, the admin signs in and saves a link,
	// the scheduler runs, and account and link survive a restart. Then the same sign-in and link on PostgreSQL and
	// MariaDB, whose clients load the first schema.
	register("linkace", func(t *T) {
		const base = "http://127.0.0.1:18087"
		const email = "smoke@quench-works.com"
		const pw = "Smoke-LinkAce-2026"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		flagsFor := func(kind string, env ...string) []string {
			vol := t.Name("data-" + kind)
			t.Docker("volume", "create", vol)
			t.Cleanup(func() { docker("volume", "rm", vol) })
			f := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/var/lib/linkace", "-p", "127.0.0.1:18087:8080",
				"-e", "APP_KEY=base64:UXVlbmNoS29lbFNtb2tlS2V5MDEyMzQ1Njc4OWFiYzA=", "-e", "APP_URL=" + base}
			for _, e := range env {
				f = append(f, "-e", e)
			}
			return f
		}
		flags := flagsFor("sqlite")
		if out, code := t.RunCode(flags); code == 0 || !strings.Contains(out, "set ADMIN_EMAIL and ADMIN_PASSWORD") {
			t.Fatalf("a start without a first admin: exit %d\n%s", code, out)
		}
		admin := []string{"ADMIN_EMAIL=" + email, "ADMIN_PASSWORD=" + pw}
		flags = append(flags, "-e", admin[0], "-e", admin[1])
		start := func(name string, flags []string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/_health", 120, name)
		}
		var cl *http.Client
		fresh := func() {
			jar, _ := cookiejar.New(nil)
			cl = &http.Client{Jar: jar, Timeout: 30 * time.Second}
		}
		fresh()
		// do returns the status, the final path and the body
		do := func(r *http.Response, err error) (int, string, string) {
			if err != nil {
				t.Fatalf("%v", err)
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, r.Request.URL.Path, string(b)
		}
		post := func(from, to string, form url.Values) (int, string, string) {
			_, _, page := do(cl.Get(base + from))
			form.Set("_token", t.Match(page, `name="_token" value="([^"]+)"`, "CSRF token on "+from))
			return do(cl.PostForm(base+to, form))
		}
		login := func(pass string) (int, string, string) {
			return post("/login", "/login", url.Values{"email": {email}, "password": {pass}})
		}
		const link = "http://127.0.0.1:8080/login"
		signInAndSave := func(name string) {
			if c, at, b := login(pw); c != 200 || at != "/dashboard" {
				t.Fatalf("login: %d at %s\n%s\n%s", c, at, b, t.Logs(name))
			}
			if c, at, b := post("/links/create", "/links", url.Values{"url": {link}, "visibility": {"1"}}); c != 200 || !strings.HasPrefix(at, "/links/") {
				t.Fatalf("save a link: %d at %s\n%s\n%s", c, at, b, t.Logs(name))
			}
		}
		name := t.Name("")
		start(name, flags)
		for _, p := range []string{"/setup/start", "/setup/account", "/setup/database"} {
			if c, at, _ := do(cl.Get(base + p)); c != 200 || at != "/login" {
				t.Fatalf("%s is open: %d at %s", p, c, at)
			}
		}
		if _, at, _ := login("wrong-password-1"); at != "/login" {
			t.Fatalf("a wrong password led to %s", at)
		}
		signInAndSave(name)
		t.waitFor(90, time.Second, name, "the scheduler does not run", func() bool {
			l := t.Logs(name)
			return strings.Contains(l, "No scheduled commands are ready to run") || strings.Contains(l, "DONE")
		})
		docker("rm", "-f", name)
		again := t.Name("again")
		start(again, flags)
		if c, at, b := do(cl.Get(base + "/links")); c != 200 || at != "/links" || !strings.Contains(b, link) {
			t.Fatalf("the link after a restart: %d at %s\n%s", c, at, b)
		}
		docker("rm", "-f", again)
		for kind, d := range map[string][]string{
			"pgsql": {leantimePostgres, "POSTGRES_PASSWORD=" + pw, "POSTGRES_USER=linkace", "POSTGRES_DB=links"},
			"mysql": {snipeMariaDB, "MARIADB_ROOT_PASSWORD=" + pw, "MARIADB_PASSWORD=" + pw, "MARIADB_USER=linkace", "MARIADB_DATABASE=links"},
		} {
			args := []string{"run", "-d", "--name", t.Name("db-" + kind), "--network", net, "--network-alias", "db-" + kind}
			for _, e := range d[1:] {
				args = append(args, "-e", e)
			}
			t.Cleanup(func() { docker("rm", "-f", t.Name("db-"+kind)) })
			t.Docker(append(args, d[0])...)
			name := t.Name(kind)
			fresh()
			start(name, flagsFor(kind, append(admin, "DB_CONNECTION="+kind, "DB_HOST=db-"+kind, "DB_DATABASE=links", "DB_USERNAME=linkace", "DB_PASSWORD="+pw)...))
			signInAndSave(name)
			t.Docker("exec", "-e", "BACKUP_ENABLED=true", name, "sh", "-c", `php artisan backup:run --only-db --disable-notifications >/tmp/b 2>&1 || { cat /tmp/b; exit 1; }
				z="$(find /var/lib/linkace/storage -name '*.zip' | tail -1)" && test -n "$z" && unzip -p "$z" | grep -a -q '`+link+`'`)
			docker("rm", "-f", name)
		}
		t.Logf("smoke test passed (linkace %s: read-only boot on SQLite, first admin from the environment, setup pages closed, wrong password refused, a link saved and kept across a restart; the same on PostgreSQL and MariaDB, with LinkAce's own backup of the database; user %s)", t.Want, u)
	})
}
