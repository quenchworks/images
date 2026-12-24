package smoke

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"
)

// fider: migrate and serve against PostgreSQL on a read-only root, sign up the first administrator with the key that
// would have been emailed, create a post, and read it back from the page V8 renders for crawlers.
func init() {
	register("fider", func(t *T) {
		const base, dbpw = "http://127.0.0.1:18127", "Smoke-Db-2026"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db := t.Name("db")
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "POSTGRES_PASSWORD="+dbpw,
			"-e", "POSTGRES_USER=fider", "-e", "POSTGRES_DB=fider_db", leantimePostgres)
		t.Cleanup(func() { docker("rm", "-f", db) })
		sql := func(q string) (string, error) {
			return docker("exec", "-e", "PGPASSWORD="+dbpw, db, "psql", "-h", "127.0.0.1", "-U", "fider", "-d", "fider_db", "-tAc", q)
		}
		t.waitFor(60, 2*time.Second, db, "postgres did not become ready", func() bool { _, err := sql("select 1"); return err == nil })

		flags := []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-e", "BASE_URL=" + base,
			"-e", "DATABASE_URL=postgres://fider:" + dbpw + "@db:5432/fider_db?sslmode=disable",
			"-e", "JWT_SECRET=quench-smoke-jwt-secret-0123456789abcdef0123456789abcdef", "-e", "EMAIL_NOREPLY=noreply@example.com",
			"-e", "EMAIL_SMTP_HOST=127.0.0.1", "-e", "EMAIL_SMTP_PORT=2525"}
		if out, err := t.RunFlags(flags, "migrate"); err != nil {
			t.Fatalf("migrate: %v\n%s", err, out)
		}
		name := t.Name("")
		t.Start(name, append([]string{"-p", "127.0.0.1:18127:3000"}, flags...))
		t.waitCode(base+"/_health", 60, time.Second, name, http.StatusOK)

		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar, Timeout: 20 * time.Second}
		do := func(method, path, body, ua string) (int, string) {
			req, err := http.NewRequest(method, base+path, strings.NewReader(body))
			if err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
			if body != "" { // a page asked for with a JSON content type comes back as JSON
				req.Header.Set("Content-Type", "application/json")
			}
			req.Header.Set("User-Agent", ua)
			res, err := cl.Do(req)
			if err != nil {
				t.Fatalf("%s %s: %v\n%s", method, path, err, t.Logs(name))
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res.StatusCode, string(b)
		}
		const browser, bot = "Mozilla/5.0 smoke", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
		if c, b := do("POST", "/_api/tenants", `{"tenantName":"Quench smoke","name":"Admin","email":"admin@example.com","legalAgreement":true}`, browser); c != http.StatusOK {
			t.Fatalf("sign up: %d %s\n%s", c, b, t.Logs(name))
		}
		const post = `{"title":"Quench smoke idea number one","description":"Rendered by V8."}`
		key, err := sql("select key from email_verifications order by id desc limit 1")
		if key = strings.TrimSpace(key); err != nil || key == "" {
			t.Fatalf("no sign-up key in the database: %v %s", err, key)
		}
		if c, b := do("GET", "/signup/verify?k="+key, "", browser); c != http.StatusOK {
			t.Fatalf("verify sign-up: %d %s\n%s", c, b, t.Logs(name))
		}
		// while the site is pending every request gets a page with status 200, so a stranger is tried only now
		if r, err := http.Post(base+"/api/v1/posts", "application/json", strings.NewReader(post)); err != nil || (r.StatusCode != http.StatusUnauthorized && r.StatusCode != http.StatusForbidden) {
			t.Fatalf("a post without signing in was not refused: %v %v", r, err)
		}
		if n, err := sql("select count(*) from posts"); err != nil || strings.TrimSpace(n) != "0" {
			t.Fatalf("posts before the first one: %s %v", n, err)
		}
		if c, b := do("POST", "/api/v1/posts", post, browser); c != http.StatusOK {
			t.Fatalf("create post: %d %s\n%s", c, b, t.Logs(name))
		}
		_, page := do("GET", "/", "", bot)
		// the props JSON holds the title too; only the server-rendered markup has it as element text
		if !strings.Contains(page, ">Quench smoke idea number one<") {
			t.Fatalf("the crawler page was not rendered on the server\n%.1500s\n%s", page, t.Logs(name))
		}
		t.Logf("smoke test passed (fider %s: migration, read-only root, sign-up, anonymous post refused, post created and rendered by V8; user %s)", t.Want, u)
	})
}
