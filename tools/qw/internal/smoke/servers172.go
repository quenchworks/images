package smoke

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func init() {
	// Against the catalog's PostgreSQL, on a read-only root with /var/lib/flarum on a volume: the first start installs
	// the forum with the admin from FLARUM_ADMIN_*, the forum page renders with its compiled assets, a wrong password
	// gets no API token, the admin's token posts a discussion that the public API lists, and after a restart
	// (config.php rewritten from the environment, migrations, assets republished) the discussion and the login remain.
	register("flarum", func(t *T) {
		const base = "http://127.0.0.1:18172"
		const dbpw, pw = "Smoke-Db-2026", "Smoke-Flarum-2026x"
		const title = "Quench smoke discussion"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db := t.Name("db")
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "POSTGRES_PASSWORD="+dbpw,
			"-e", "POSTGRES_USER=flarum", "-e", "POSTGRES_DB=flarum_db", leantimePostgres)
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.waitFor(60, 2*time.Second, db, "postgres did not become ready", func() bool {
			_, err := docker("exec", "-e", "PGPASSWORD="+dbpw, db, "psql", "-h", "127.0.0.1", "-U", "flarum", "-d", "flarum_db", "-tAc", "select 1")
			return err == nil
		})
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/var/lib/flarum",
			"-p", "127.0.0.1:18172:8080", "-e", "FLARUM_URL=" + base, "-e", "FLARUM_DB_DRIVER=pgsql", "-e", "FLARUM_DB_HOST=db",
			"-e", "FLARUM_DB_NAME=flarum_db", "-e", "FLARUM_DB_USER=flarum", "-e", "FLARUM_DB_PASSWORD=" + dbpw,
			"-e", "FLARUM_ADMIN_PASSWORD=" + pw, "-e", "FLARUM_TITLE=Quench Smoke Forum"}
		jsonHdr := map[string]string{"Content-Type": "application/json", "Accept": "application/json"}
		token := func(pass string) (int, string) {
			code, b := DoH("POST", base+"/api/token", `{"identification":"admin","password":"`+pass+`"}`, jsonHdr)
			var r struct{ Token string }
			_ = json.Unmarshal([]byte(b), &r)
			return code, r.Token
		}
		up := func(name string) {
			t.waitFor(150, 2*time.Second, name, "the forum page did not render", func() bool {
				c, b := Get(base + "/")
				return c == http.StatusOK && strings.Contains(b, "Quench Smoke Forum")
			})
		}
		name := t.Name("")
		t.Start(name, flags)
		up(name)
		_, page := Get(base + "/")
		// the compiled forum bundle is served from the assets on the volume
		i := strings.Index(page, "/assets/forum")
		if i < 0 {
			t.Fatalf("no compiled forum asset on the page:\n%s", t.Logs(name))
		}
		asset := page[i:]
		asset = asset[:strings.IndexAny(asset, `"'?`)]
		if c, _ := Get(base + asset); c != http.StatusOK {
			t.Fatalf("the forum asset %s: %d\n%s", asset, c, t.Logs(name))
		}
		if c, tok := token("wrong-password-1"); c == http.StatusOK || tok != "" {
			t.Fatalf("a wrong password got a token: %d", c)
		}
		c, tok := token(pw)
		if c != http.StatusOK || tok == "" {
			t.Fatalf("the admin got no token: %d\n%s", c, t.Logs(name))
		}
		auth := map[string]string{"Content-Type": "application/vnd.api+json", "Accept": "application/vnd.api+json", "Authorization": "Token " + tok}
		body := `{"data":{"type":"discussions","attributes":{"title":"` + title + `","content":"Posted by the QuenchWorks smoke test."}}}`
		if c, b := DoH("POST", base+"/api/discussions", body, auth); c != http.StatusCreated {
			t.Fatalf("posting a discussion: %d %s\n%s", c, b, t.Logs(name))
		}
		_, list := Get(base + "/api/discussions")
		t.Contains(list, title, "the public discussion list")
		docker("rm", "-f", name)
		again := t.Name("again")
		t.Start(again, flags)
		up(again)
		if c, tok := token(pw); c != http.StatusOK || tok == "" {
			t.Fatalf("the admin got no token after a restart: %d\n%s", c, t.Logs(again))
		}
		_, list = Get(base + "/api/discussions")
		t.Contains(list, title, "the discussion list after a restart")
		t.Logf("smoke test passed (flarum %s: read-only boot on PostgreSQL, installed from the environment, compiled assets served, wrong password refused, the admin's API token posts a discussion the public API lists, kept across a restart; user %s)", t.Want, u)
	})
}
