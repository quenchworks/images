package smoke

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func init() {
	// Against the catalog's PostgreSQL and Valkey, on a read-only root: migrate and createadmin from the same image, granian
	// with the static files, the Celery worker. The form login refuses a wrong password, a component is imported from a Git
	// server by the worker, a translation is written through the API and pushed back to that server, and it is still there
	// after a restart. A Borg backup is made and listed: Borg runs with a newer msgpack than it asks for.
	register("weblate", func(t *T) {
		const base = "http://127.0.0.1:18124"
		const dbpw, kvpw, adminpw = "Smoke-Db-2026", "Smoke-Kv-2026", "Smoke-Weblate-Admin-2026!"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db, kv, vol := t.Name("db"), t.Name("kv"), t.Name("data")
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "POSTGRES_PASSWORD="+dbpw,
			"-e", "POSTGRES_USER=weblate", "-e", "POSTGRES_DB=weblate_db", leantimePostgres)
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Docker("run", "-d", "--name", kv, "--network", net, "--network-alias", "kv", "ghcr.io/quenchworks/images/valkey:9.1.3", "--requirepass", kvpw)
		t.Cleanup(func() { docker("rm", "-f", kv) })
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		t.waitFor(60, 2*time.Second, db, "postgres did not become ready", func() bool {
			_, err := docker("exec", "-e", "PGPASSWORD="+dbpw, db, "psql", "-h", "127.0.0.1", "-U", "weblate", "-d", "weblate_db", "-tAc", "select 1")
			return err == nil
		})

		// the Git server: this image's own git, serving one repository with an untranslated Czech file. The image has no
		// git-daemon, but git:// is one line that names the service, then the socket belongs to git.
		const gitSrv = `import socketserver, subprocess
class H(socketserver.BaseRequestHandler):
    def handle(self):
        n = int(self.request.recv(4, 0x100), 16)
        svc, path = self.request.recv(n - 4, 0x100).split(b"\0")[0].decode().split()
        if svc in ("git-upload-pack", "git-receive-pack"):
            subprocess.run(["git", svc[4:], "/srv" + path], stdin=self.request, stdout=self.request)
socketserver.ThreadingTCPServer.allow_reuse_address = True
s = socketserver.ThreadingTCPServer(("0.0.0.0", 9418), H)
print("Ready to rumble", flush=True)
s.serve_forever()`
		srv := t.Name("git")
		t.Start(srv, []string{"--network", net, "--network-alias", "gitsrv", "--tmpfs", "/srv:rw,mode=1777", "-e", "HOME=/tmp", "-e", "SRV=" + gitSrv}, "sh", "-ec", `
			git config --global user.email smoke@example.com; git config --global user.name Smoke; git config --global init.defaultBranch main
			git init -q --bare /srv/app.git; git clone -q /srv/app.git /srv/w; mkdir /srv/w/locale
			printf 'msgid ""\nmsgstr ""\n"Content-Type: text/plain; charset=UTF-8\\n"\n"Language: cs\\n"\n\nmsgid "Good morning"\nmsgstr ""\n' > /srv/w/locale/cs.po
			git -C /srv/w add locale; git -C /srv/w commit -qm first; git -C /srv/w push -q origin HEAD:main
			exec python -c "$SRV"`)
		t.WaitLog(srv, "Ready to rumble", 30)

		env := []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--tmpfs", "/app/cache:rw,mode=1777", "-v", vol + ":/app/data",
			"-e", "POSTGRES_HOST=db", "-e", "POSTGRES_DB=weblate_db", "-e", "POSTGRES_USER=weblate", "-e", "POSTGRES_PASSWORD=" + dbpw,
			"-e", "REDIS_HOST=kv", "-e", "REDIS_PASSWORD=" + kvpw, "-e", "WEBLATE_SITE_DOMAIN=127.0.0.1:18124", "-e", "WEBLATE_REGISTRATION_OPEN=0",
			"-e", "WEBLATE_VCS_ALLOW_SCHEMES=git", "-e", "WEBLATE_VCS_RESTRICT_PRIVATE=0",
			"-e", "WEBLATE_SECRET_KEY=quench-smoke-secret-key-0123456789abcdef0123456789abcdef"}
		if out, err := t.RunFlags(env, "weblate", "migrate", "--noinput"); err != nil {
			t.Fatalf("migrate failed: %v\n%s", err, out)
		}
		if out, err := t.RunFlags(env, "weblate", "createadmin", "--username", "admin", "--password", adminpw, "--email", "admin@example.com"); err != nil {
			t.Fatalf("createadmin failed: %v\n%s", err, out)
		}
		web, worker := t.Name("web"), t.Name("worker")
		t.Start(web, append([]string{"-p", "127.0.0.1:18124:8080"}, env...))
		t.Start(worker, append([]string{"-e", "CELERY_WORKER_RUNNING=1"}, env...),
			"celery", "--app=weblate.utils", "worker", "--queues=celery,notify,memory,translate,backup", "--concurrency=2")
		up := func() {
			t.waitFor(90, 2*time.Second, web, "the health check did not answer", func() bool {
				c, b := Get(base + "/healthz/")
				return c == http.StatusOK && b == "ok"
			})
		}
		up()

		login := func(pw string) bool {
			jar, _ := cookiejar.New(nil)
			cl := &http.Client{Jar: jar, Timeout: 30 * time.Second}
			page := func(r *http.Response, err error) string {
				if err != nil {
					t.Fatalf("login: %v\n%s", err, t.Logs(web))
				}
				defer r.Body.Close()
				b, _ := io.ReadAll(r.Body)
				return string(b)
			}
			form := page(cl.Get(base + "/accounts/login/"))
			page(cl.PostForm(base+"/accounts/login/", url.Values{"username": {"admin"}, "password": {pw},
				"csrfmiddlewaretoken": {t.Match(form, `name="csrfmiddlewaretoken" value="([^"]+)"`, "login form")}}))
			r, err := cl.Get(base + "/accounts/profile/")
			page(r, err)
			return r.Request.URL.Path == "/accounts/profile/"
		}
		if login("wrong-password-1") {
			t.Fatalf("a wrong password signed in")
		}
		if !login(adminpw) {
			t.Fatalf("the admin could not sign in\n%s", t.Logs(web))
		}
		_, page := Get(base + "/accounts/login/")
		css := t.Match(page, `href="(/static/[^"]+\.css)"`, "a stylesheet")
		if c, _ := Get(base + css); c != http.StatusOK {
			t.Fatalf("static file %s not served (%d)", css, c)
		}

		key := t.Match(t.Docker("exec", web, "weblate", "shell", "-c",
			"from weblate.auth.models import User; print(User.objects.get(username='admin').auth_token.key)"), `wlu_\w+`, "the admin's API token")
		h := map[string]string{"Content-Type": "application/json", "Accept": "application/json", "Authorization": "Token " + key}
		if c, _ := DoH("POST", base+"/api/projects/", `{"name":"X","slug":"x","web":"https://example.com/"}`, map[string]string{"Content-Type": "application/json"}); c != http.StatusUnauthorized && c != http.StatusForbidden {
			t.Fatalf("a project could be made without a token: %d", c)
		}
		if c, b := DoH("POST", base+"/api/projects/", `{"name":"Smoke","slug":"smoke","web":"https://example.com/"}`, h); c != http.StatusCreated {
			t.Fatalf("create project: %d %s", c, b)
		}
		if c, b := DoH("POST", base+"/api/projects/smoke/components/", `{"name":"App","slug":"app","vcs":"git","repo":"git://gitsrv/app.git","push":"git://gitsrv/app.git",
			"branch":"main","filemask":"locale/*.po","file_format":"po","new_lang":"none","license":"MIT"}`, h); c != http.StatusCreated {
			t.Fatalf("create component: %d %s", c, b)
		}
		var units struct {
			Results []struct {
				URL    string   `json:"url"`
				Source []string `json:"source"`
				Target []string `json:"target"`
			} `json:"results"`
		}
		read := func() {
			_, b := DoH("GET", base+"/api/translations/smoke/app/cs/units/", "", h)
			units.Results = nil
			_ = json.Unmarshal([]byte(b), &units)
		}
		t.waitFor(60, 2*time.Second, worker, "the worker did not import the component", func() bool { read(); return len(units.Results) == 1 })
		if units.Results[0].Source[0] != "Good morning" {
			t.Fatalf("unexpected unit %+v", units.Results[0])
		}
		t.Contains(t.Docker("exec", web, "hg", "version", "-q"), "Mercurial", "hg version")
		id := regexp.MustCompile(`/units/\d+/`).FindString(units.Results[0].URL)
		if c, b := DoH("PATCH", base+"/api"+id, `{"state":20,"target":["Dobré ráno"]}`, h); c != http.StatusOK {
			t.Fatalf("translate: %d %s", c, b)
		}
		t.waitFor(30, 2*time.Second, web, "the translation was not pushed to the Git server", func() bool {
			DoH("POST", base+"/api/components/smoke/app/repository/", `{"operation":"push"}`, h)
			out, _ := docker("exec", srv, "git", "-C", "/srv/app.git", "show", "main:locale/cs.po")
			return strings.Contains(out, `msgstr "Dobré ráno"`)
		})

		t.Docker("restart", web)
		up()
		if read(); len(units.Results) != 1 || units.Results[0].Target[0] != "Dobré ráno" {
			t.Fatalf("the translation is gone after a restart: %+v", units.Results)
		}

		borg := t.Docker("exec", "-e", "BORG_PASSPHRASE=smoke", "-e", "BORG_BASE_DIR=/tmp/borg", web, "sh", "-ec",
			"borg init -e repokey-blake2 /tmp/bk; borg create /tmp/bk::one /app/data/ssh /app/data/vcs; borg check --verify-data /tmp/bk; borg list /tmp/bk::one")
		t.Contains(borg, "locale/cs.po", "the Borg backup")
		ocr := t.Docker("exec", web, "python", "-c", "import tesserocr; print(tesserocr.tesseract_version(), tesserocr.get_languages())")
		t.Contains(ocr, "'eng'", "text recognition languages")
		t.WantVersion(t.Docker("exec", web, "weblate", "--version"))
		t.Logf("smoke test passed (weblate %s: migrate, createadmin, read-only granian with static files, wrong password refused, component imported from Git by the worker, translation pushed back and kept after a restart, Borg backup verified; user %s)", t.Want, u)
	})
}
