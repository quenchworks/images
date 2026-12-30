package smoke

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"
)

func init() {
	// Against the catalog's PostgreSQL and Valkey, on a read-only root: `inventree update`, gunicorn and the worker from one
	// image. A stock location made through the API goes into a PDF that the worker renders (WeasyPrint, Pango, QR code), a
	// wrong password gets no token, /auth/ (what a proxy asks before it serves an uploaded file) refuses a stranger, and
	// the location is still there after a restart and a second update.
	register("inventree", func(t *T) {
		const base = "http://127.0.0.1:18126"
		const dbpw, kvpw, adminpw = "Smoke-Db-2026", "Smoke-Kv-2026", "Smoke-Inventree-Admin-2026!"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db, kv, vol := t.Name("db"), t.Name("kv"), t.Name("data")
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "POSTGRES_PASSWORD="+dbpw,
			"-e", "POSTGRES_USER=inventree", "-e", "POSTGRES_DB=inventree_db", leantimePostgres)
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Docker("run", "-d", "--name", kv, "--network", net, "--network-alias", "kv", "ghcr.io/quenchworks/images/valkey:9.1.3", "--requirepass", kvpw)
		t.Cleanup(func() { docker("rm", "-f", kv) })
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		t.waitFor(60, 2*time.Second, db, "postgres did not become ready", func() bool {
			_, err := docker("exec", "-e", "PGPASSWORD="+dbpw, db, "psql", "-h", "127.0.0.1", "-U", "inventree", "-d", "inventree_db", "-tAc", "select 1")
			return err == nil
		})

		env := []string{"--network", net, "--read-only", "--cap-drop", "ALL", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/app/data",
			"-e", "INVENTREE_SITE_URL=" + base, "-e", "INVENTREE_DB_ENGINE=postgresql", "-e", "INVENTREE_DB_HOST=db", "-e", "INVENTREE_DB_PORT=5432",
			"-e", "INVENTREE_DB_NAME=inventree_db", "-e", "INVENTREE_DB_USER=inventree", "-e", "INVENTREE_DB_PASSWORD=" + dbpw,
			"-e", "INVENTREE_CACHE_ENABLED=true", "-e", "INVENTREE_CACHE_HOST=kv", "-e", "INVENTREE_CACHE_PASSWORD=" + kvpw,
			"-e", "INVENTREE_ADMIN_USER=admin", "-e", "INVENTREE_ADMIN_EMAIL=admin@example.com", "-e", "INVENTREE_ADMIN_PASSWORD=" + adminpw}
		update := func() {
			if out, err := t.RunFlags(env, "inventree", "update"); err != nil {
				t.Fatalf("inventree update failed: %v\n%s", err, out)
			}
		}
		update()
		web, worker := t.Name("web"), t.Name("worker")
		t.Start(web, append([]string{"-p", "127.0.0.1:18126:8000"}, env...))
		t.Start(worker, env, "inventree", "qcluster")
		up := func() {
			t.waitFor(90, 2*time.Second, web, "the health check did not answer", func() bool {
				c, _ := Get(base + "/api/system/health/")
				return c == http.StatusOK
			})
		}
		up()

		_, page := Get(base + "/web/")
		js := t.Match(page, `src="(/static/web/[^"]+\.js)"`, "the web client's script")
		if c, _ := Get(base + js); c != http.StatusOK {
			t.Fatalf("static file %s not served (%d)", js, c)
		}

		// as the web client does: 1.8 has password sign-in for API clients off in a new installation (INVENTREE_AUTH_METHODS)
		token := func(pw string) (int, string) {
			jar, _ := cookiejar.New(nil)
			cl := &http.Client{Jar: jar, Timeout: 30 * time.Second}
			do := func(method, path, body string, into any) int {
				r, _ := http.NewRequest(method, base+path, strings.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				for _, c := range jar.Cookies(r.URL) {
					if c.Name == "csrftoken" {
						r.Header.Set("X-CSRFToken", c.Value)
					}
				}
				res, err := cl.Do(r)
				if err != nil {
					t.Fatalf("%s: %v\n%s", path, err, t.Logs(web))
				}
				defer res.Body.Close()
				_ = json.NewDecoder(res.Body).Decode(into)
				return res.StatusCode
			}
			var j struct{ Token string }
			do("GET", "/api/auth/v1/config", "", &j)
			do("POST", "/api/auth/v1/auth/login", fmt.Sprintf(`{"username":"admin","password":%q}`, pw), &j)
			return do("GET", "/api/user/token/", "", &j), j.Token
		}
		r, _ := http.NewRequest("GET", base+"/api/user/token/", nil)
		r.SetBasicAuth("admin", adminpw)
		if res, err := http.DefaultClient.Do(r); err != nil || res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("the API took a password without a sign-in: %v %v", res, err)
		}
		if c, k := token("wrong"); c == http.StatusOK || k != "" {
			t.Fatalf("a wrong password got a token (%d)", c)
		}
		c, key := token(adminpw)
		if key == "" {
			t.Fatalf("the admin got no token: %d\n%s", c, t.Logs(web))
		}
		h := map[string]string{"Content-Type": "application/json", "Accept": "application/json", "Authorization": "Token " + key}
		api := func(method, path, body string, want int, into any) {
			c, b := DoH(method, base+path, body, h)
			if c != want {
				t.Fatalf("%s %s: %d %s\n%s", method, path, c, b, t.Logs(web))
			}
			if into != nil && json.Unmarshal([]byte(b), into) != nil {
				t.Fatalf("%s %s: not JSON: %s", method, path, b)
			}
		}
		if c, _ := Get(base + "/auth/"); c != http.StatusUnauthorized {
			t.Fatalf("/auth/ let a stranger through: %d", c)
		}
		api("GET", "/auth/", "", http.StatusOK, nil)

		var info struct {
			Version       string
			WorkerRunning bool `json:"worker_running"`
		}
		t.waitFor(60, 2*time.Second, worker, "the worker never reported in", func() bool {
			api("GET", "/api/", "", http.StatusOK, &info)
			return info.WorkerRunning
		})
		if info.Version != t.Want {
			t.Fatalf("version %q, want %q", info.Version, t.Want)
		}

		var loc struct{ Pk int }
		api("POST", "/api/stock/location/", `{"name":"Shelf Ω-1","description":"رف القطع"}`, http.StatusCreated, &loc)
		type tpl struct {
			Pk        int
			ModelType string `json:"model_type"`
		}
		var tpls []tpl
		api("GET", "/api/report/template/?model_type=stocklocation", "", http.StatusOK, &tpls)
		if len(tpls) == 0 {
			t.Fatalf("no report template for a stock location\n%s", t.Logs(web))
		}
		var out struct {
			Pk       int
			Complete bool
			Output   string
			Errors   any
		}
		api("POST", "/api/report/print/", fmt.Sprintf(`{"template":%d,"items":[%d]}`, tpls[0].Pk, loc.Pk), http.StatusCreated, &out)
		t.waitFor(60, 2*time.Second, worker, "the worker made no report", func() bool {
			api("GET", fmt.Sprintf("/api/data-output/%d/", out.Pk), "", http.StatusOK, &out)
			return out.Complete || out.Errors != nil
		})
		if !strings.HasSuffix(out.Output, ".pdf") {
			t.Fatalf("report failed: %+v\n%s", out, t.Logs(worker))
		}
		file := "/app/data" + out.Output[strings.Index(out.Output, "/media/"):]
		text := t.Docker("exec", web, "pdftotext", file, "-")
		t.Contains(text, "Shelf Ω-1", "the PDF report")
		t.Contains(t.Docker("exec", web, "pdffonts", file), "yes", "the PDF's embedded fonts")

		t.Docker("rm", "-f", web, worker)
		update()
		t.Start(web, append([]string{"-p", "127.0.0.1:18126:8000"}, env...))
		up()
		var again struct{ Name string }
		api("GET", fmt.Sprintf("/api/stock/location/%d/", loc.Pk), "", http.StatusOK, &again)
		if again.Name != "Shelf Ω-1" {
			t.Fatalf("the location is gone after an update: %+v", again)
		}
		t.Docker("exec", web, "pg_dump", "--version")
		t.Logf("smoke test passed (inventree %s: update, read-only gunicorn with static files, wrong password and stranger refused, a PDF report by the worker, data kept through a second update; user %s)", t.Want, u)
	})
}
