package smoke

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

func init() {
	// Against the catalog's PostgreSQL, on a read-only root with /var/lib/koillection on a volume: the first start
	// migrates and creates the admin from KOILLECTION_ADMIN_*, so the open first-connection page is gone; the
	// collections page needs a login, a wrong password is refused, the right one signs in on the web form, the JWT
	// API issues a token and creates a collection that the web page then lists, and after a restart the keypair and
	// the data are still there.
	register("koillection", func(t *T) {
		const base = "http://127.0.0.1:18171"
		const dbpw, pw = "Smoke-Db-2026", "Smoke-Koillection-2026x"
		const title = "Quench Smoke Collection"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db := t.Name("db")
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "POSTGRES_PASSWORD="+dbpw,
			"-e", "POSTGRES_USER=koillection", "-e", "POSTGRES_DB=koillection_db", leantimePostgres)
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.waitFor(60, 2*time.Second, db, "postgres did not become ready", func() bool {
			_, err := docker("exec", "-e", "PGPASSWORD="+dbpw, db, "psql", "-h", "127.0.0.1", "-U", "koillection", "-d", "koillection_db", "-tAc", "select 1")
			return err == nil
		})
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/var/lib/koillection",
			"-p", "127.0.0.1:18171:8080", "-e", "APP_SECRET=smoke-secret-0123456789abcdef", "-e", "JWT_PASSPHRASE=smoke-jwt-pass",
			"-e", "DB_DRIVER=pdo_pgsql", "-e", "DB_NAME=koillection_db", "-e", "DB_HOST=db", "-e", "DB_PORT=5432",
			"-e", "DB_USER=koillection", "-e", "DB_PASSWORD=" + dbpw, "-e", "DB_VERSION=18",
			"-e", "KOILLECTION_ADMIN_USERNAME=admin", "-e", "KOILLECTION_ADMIN_PASSWORD=" + pw}
		var c *http.Client
		fresh := func() {
			jar, _ := cookiejar.New(nil)
			c = &http.Client{Jar: jar, Timeout: 60 * time.Second}
		}
		do := func(method, path string, v url.Values) (string, string) {
			var body io.Reader
			if v != nil {
				body = strings.NewReader(v.Encode())
			}
			req, _ := http.NewRequest(method, base+path, body)
			if v != nil {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			r, err := c.Do(req)
			if err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.Request.URL.Path, string(b)
		}
		login := func(pass string) bool {
			fresh()
			_, page := do("GET", "/", nil)
			f := dwForm(page)
			f.Set("_login", "admin")
			f.Set("_password", pass)
			do("POST", "/", f)
			p, _ := do("GET", "/collections", nil)
			return p == "/collections"
		}
		token := func() string {
			code, b := DoH("POST", base+"/api/authentication_token", `{"username":"admin","password":"`+pw+`"}`,
				map[string]string{"Content-Type": "application/json", "Accept": "application/json"})
			var r struct{ Token string }
			if code != http.StatusOK || json.Unmarshal([]byte(b), &r) != nil || r.Token == "" {
				t.Fatalf("no API token: %d %s", code, b)
			}
			return r.Token
		}
		name := t.Name("")
		t.Start(name, flags)
		t.WaitHTTP(base+"/", 180, name)
		fresh()
		if p, _ := do("GET", "/first-connection", nil); p == "/first-connection" {
			t.Fatalf("the first-connection page is open although the admin exists:\n%s", t.Logs(name))
		}
		if p, _ := do("GET", "/collections", nil); p == "/collections" {
			t.Fatalf("the collections page opened without a login")
		}
		if login("wrong-password-1") {
			t.Fatalf("a wrong password signed in")
		}
		if !login(pw) {
			t.Fatalf("the admin did not sign in:\n%s", t.Logs(name))
		}
		code, b := DoH("POST", base+"/api/collections", `{"title":"`+title+`"}`, map[string]string{
			"Content-Type": "application/json", "Accept": "application/json", "Authorization": "Bearer " + token()})
		if code != http.StatusCreated {
			t.Fatalf("creating a collection through the API: %d %s\n%s", code, b, t.Logs(name))
		}
		_, page := do("GET", "/collections", nil)
		t.Contains(page, title, "the collections page with the new collection")
		docker("rm", "-f", name)
		again := t.Name("again")
		t.Start(again, flags)
		t.WaitHTTP(base+"/", 180, again)
		if !login(pw) {
			t.Fatalf("the admin did not sign in after a restart:\n%s", t.Logs(again))
		}
		code, b = DoH("GET", base+"/api/collections", "", map[string]string{"Accept": "application/json", "Authorization": "Bearer " + token()})
		if code != http.StatusOK || !strings.Contains(b, title) {
			t.Fatalf("the collection after a restart: %d %s", code, b)
		}
		t.Logf("smoke test passed (koillection %s: read-only boot on PostgreSQL, admin from the environment with the first-connection page closed, login required, wrong password refused, JWT API creates a collection the web lists, kept across a restart; user %s)", t.Want, u)
	})
}
