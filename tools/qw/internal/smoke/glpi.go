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
	// On a read-only rootfs, on MariaDB: no start without a database or an admin password; an install that was cut off is
	// done again; the four accounts that GLPI ships with public passwords do not open; there is no web installer. The admin
	// makes a computer, a ticket and a document and reads them back, the scheduled jobs run. After a restart too, where
	// another admin password in the environment changes nothing.
	register("glpi", func(t *T) {
		const base = "http://127.0.0.1:18089"
		const pw = "Smoke-GLPI-2026"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db := t.Name("db")
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "MARIADB_PASSWORD="+pw, "-e", "MARIADB_USER=assets", "-e", "MARIADB_DATABASE=glpi", "-e", "MARIADB_ROOT_PASSWORD="+pw, snipeMariaDB)
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := func(env ...string) []string {
			f := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/var/lib/glpi", "-p", "127.0.0.1:18089:8080"}
			for _, e := range env {
				f = append(f, "-e", e)
			}
			return f
		}
		conn := []string{"GLPI_DB_HOST=db", "GLPI_DB_USER=assets", "GLPI_DB_PASSWORD=" + pw}
		with := func(admin string) []string { return append(append([]string{}, conn...), "GLPI_ADMIN_PASSWORD="+admin) }
		for want, env := range map[string][]string{
			"GLPI_DB_HOST is not set":    {"GLPI_ADMIN_PASSWORD=" + pw},
			"set GLPI_ADMIN_PASSWORD":    conn,
			"at least 8 characters, for": with("short"),
		} {
			if out, code := t.RunCode(flags(env...)); code == 0 || !strings.Contains(out, want) {
				t.Fatalf("a start that must fail with %q: exit %d\n%s", want, code, out)
			}
		}

		var client *http.Client
		call := func(method, path string, form url.Values) (int, string) {
			var rd io.Reader
			if form != nil {
				rd = strings.NewReader(form.Encode())
			}
			req, _ := http.NewRequest(method, base+path, rd)
			req.Header.Set("X-Forwarded-For", "203.0.113.7")
			if form != nil {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			r, err := client.Do(req)
			if err != nil {
				return 0, err.Error()
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, r.Header.Get("Location") + string(b)
		}
		login := func(user, pass string) bool {
			jar, _ := cookiejar.New(nil)
			client = &http.Client{Jar: jar, Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			call("GET", "/", nil)
			call("POST", "/front/login.php", url.Values{"login_name": {user}, "login_password": {pass}})
			c, b := call("GET", "/front/central.php", nil)
			return c == 200 && strings.Contains(b, "Standard interface")
		}
		must := func(name, method, path string, form url.Values, code int, want string) {
			if c, b := call(method, path, form); c != code || !strings.Contains(b, want) {
				t.Fatalf("%s %s: %d, want %d and %q\n%.1500s\n%s", method, path, c, code, want, b, t.Logs(name))
			}
		}
		check := func(name string) {
			for _, p := range [][2]string{{"glpi", "glpi"}, {"tech", "tech"}, {"normal", "normal"}, {"post-only", "postonly"}, {"glpi", "wrong-password"}, {"glpi", ""}} {
				if login(p[0], p[1]) {
					t.Fatalf("%s signs in with %q", p[0], p[1])
				}
			}
			for _, p := range []string{"/install/install.php", "/install/update.php", "/config/config_db.php", "/files/_log/event.log", "/vendor/autoload.php"} {
				must(name, "GET", p, nil, 404, "")
			}
			if c, b := call("GET", "/front/document.send.php?docid=1", nil); c == 200 {
				t.Fatalf("a visitor reads a document: %.200s", b)
			}
			if !login("glpi", pw) {
				t.Fatalf("the admin cannot sign in\n%s", t.Logs(name))
			}
		}
		read := func(name string) {
			must(name, "GET", "/ajax/common.tabs.php?_target=/front/computer.form.php&_itemtype=Computer&_glpi_tab=Computer%24main&id=1", nil, 200, `value="SN-4711"`)
			must(name, "GET", "/front/ticket.form.php?id=1", nil, 200, "Printer down")
			must(name, "GET", "/front/document.send.php?docid=1", nil, 200, "smoke document")
			must(name, "GET", "/front/report.dynamic.php?item_type=Computer&display_type=2", nil, 200, "%PDF-")
			t.waitFor(90, 3*time.Second, name, "no scheduled job has run", func() bool {
				return strings.Contains(t.Docker("exec", name, "sh", "-c", "cat /var/lib/glpi/files/_log/cron.log 2>/dev/null || true"), "External #1: Launch")
			})
			if l := t.Logs(name); strings.Contains(l, pw) || strings.Contains(l, "Fatal error") {
				t.Fatalf("a password or a crash in the log:\n%s", l)
			}
		}

		// the header above counts only from a trusted proxy
		fooled := func(name string) bool {
			return strings.Contains(t.Docker("exec", name, "cat", "/var/lib/glpi/files/_log/event.log"), "Failed login for tech from IP 203.0.113.7")
		}

		cut := t.Name("cut")
		t.Start(cut, flags(with(pw)...))
		t.waitFor(120, time.Second, cut, "the install did not start", func() bool {
			return strings.Contains(t.Logs(cut), "Database structure created")
		})
		docker("rm", "-f", cut)

		name := t.Name("")
		t.Start(name, flags(with(pw)...))
		t.WaitHTTP(base+"/", 300, name)
		check(name)
		if fooled(name) {
			t.Fatalf("a visitor chose the own address in the log")
		}
		must(name, "POST", "/front/computer.form.php", url.Values{"add": {"1"}, "name": {"Smoke-PC"}, "serial": {"SN-4711"}, "entities_id": {"0"}}, 302, "computer.form.php?id=1")
		must(name, "POST", "/front/ticket.form.php", url.Values{"add": {"1"}, "name": {"Printer down"}, "content": {"no paper"}, "type": {"1"}, "entities_id": {"0"}}, 302, "ticket.form.php?id=1")
		t.Docker("exec", name, "sh", "-c", "echo smoke document > /var/lib/glpi/files/_tmp/smoke.txt")
		must(name, "POST", "/front/document.form.php", url.Values{"add": {"1"}, "name": {"Smoke"}, "entities_id": {"0"}, "_filename[0]": {"smoke.txt"}, "_prefix_filename[0]": {""}}, 302, "document.form.php?id=1")
		read(name)
		docker("rm", "-f", name)

		again := t.Name("again")
		t.Start(again, flags(append(with("Another-password-2026"), "GLPI_URL_BASE=https://help.example.com", "GLPI_TRUSTED_PROXIES=10.9.8.7, 0.0.0.0/0")...))
		t.WaitHTTP(base+"/", 300, again)
		check(again)
		read(again)
		if !fooled(again) {
			t.Fatalf("the address from a trusted proxy is not in the log")
		}
		if v := t.Docker("exec", db, "mariadb", "-uassets", "-p"+pw, "-N", "-e", "SELECT value FROM glpi_configs WHERE name='url_base'", "glpi"); strings.TrimSpace(v) != "https://help.example.com" {
			t.Fatalf("GLPI_URL_BASE is not the address: %q", v)
		}
		docker("rm", "-f", again)
		t.Logf("smoke test passed (glpi %s: read-only boot on MariaDB, a cut-off install, none of the public passwords, no web installer, computer, ticket and document, a PDF list, scheduled jobs, restart; user %s)", t.Want, u)
	})
}
