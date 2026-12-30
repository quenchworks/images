package smoke

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs, on PostgreSQL and then on MariaDB: no start without a database or an admin password; there is no
	// web installer; a wrong password and a visitor get nothing; the admin makes an account, a contact and a file, and reads
	// them back; the daemon runs scheduled jobs; a PHP file among the client files is not run. After a restart too, where
	// another admin password in the environment changes nothing.
	register("espocrm", func(t *T) {
		const base = "http://127.0.0.1:18089"
		const pw = "Smoke-EspoCRM-2026"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db := t.Name("db")
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "POSTGRES_PASSWORD="+pw, "-e", "POSTGRES_USER=crm", "-e", "POSTGRES_DB=espo", leantimePostgres)
		maria := t.Name("maria")
		t.Cleanup(func() { docker("rm", "-f", maria) })
		t.Docker("run", "-d", "--name", maria, "--network", net, "--network-alias", "maria", "-e", "MARIADB_PASSWORD="+pw, "-e", "MARIADB_USER=crm", "-e", "MARIADB_DATABASE=espo", "-e", "MARIADB_ROOT_PASSWORD="+pw, snipeMariaDB)

		flags := func(vol string, env ...string) []string {
			f := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/var/lib/espocrm", "-p", "127.0.0.1:18089:8080"}
			for _, e := range env {
				f = append(f, "-e", e)
			}
			return f
		}
		volume := func(n string) string {
			v := t.Name(n)
			t.Docker("volume", "create", v)
			t.Cleanup(func() { docker("volume", "rm", v) })
			return v
		}
		conn := []string{"ESPOCRM_DATABASE_HOST=db", "ESPOCRM_DATABASE_NAME=espo", "ESPOCRM_DATABASE_USER=crm", "ESPOCRM_DATABASE_PASSWORD=" + pw}
		bad := volume("bad")
		for want, env := range map[string][]string{
			"ESPOCRM_DATABASE_HOST is not set": {"ESPOCRM_ADMIN_PASSWORD=" + pw},
			"set ESPOCRM_ADMIN_PASSWORD":       conn,
			"needs at least 8 characters":      append(append([]string{}, conn...), "ESPOCRM_ADMIN_PASSWORD=short"),
			"PLATFORM is Postgresql or Mysql":  append(append([]string{}, conn...), "ESPOCRM_DATABASE_PLATFORM=Oracle"),
		} {
			if out, code := t.RunCode(flags(bad, env...)); code == 0 || !strings.Contains(out, want) {
				t.Fatalf("a start that must fail with %q: exit %d\n%s", want, code, out)
			}
		}

		type M = map[string]any
		client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		call := func(method, path, pass string, body any) (int, []byte) {
			var rd io.Reader
			if body != nil {
				b, _ := json.Marshal(body)
				rd = bytes.NewReader(b)
			}
			req, _ := http.NewRequest(method, base+path, rd)
			req.Header.Set("Content-Type", "application/json")
			if pass != "" {
				req.SetBasicAuth("admin", pass)
			}
			r, err := client.Do(req)
			if err != nil {
				return 0, []byte(err.Error())
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, b
		}
		must := func(name, method, path string, body, into any) []byte {
			c, b := call(method, path, pw, body)
			if c != 200 {
				t.Fatalf("%s %s: %d\n%.1500s\n%s", method, path, c, b, t.Logs(name))
			}
			if into != nil {
				if err := json.Unmarshal(b, into); err != nil {
					t.Fatalf("%s %s: %v\n%.500s", method, path, err, b)
				}
			}
			return b
		}
		start := func(name, vol string, env ...string) {
			t.Start(name, flags(vol, append(env, "ESPOCRM_SITE_URL="+base+"/", "ESPOCRM_CONFIG_TIME_ZONE=Europe/Berlin", "ESPOCRM_CONFIG_LOGGER__LEVEL=ERROR")...))
			t.WaitHTTP(base+"/", 240, name)
			page := string(must(name, "GET", "/", nil, nil))
			js := regexp.MustCompile(`client/lib/espo[^"?]*\.js`).FindString(page)
			if js == "" || len(must(name, "GET", "/"+js, nil, nil)) < 100000 {
				t.Fatalf("no script in the page: %q\n%.1500s", js, page)
			}
			for _, p := range []string{"/install/", "/install/index.php", "/data/config-internal.php", "/client/../data/config-internal.php", "/custom/", "/vendor/autoload.php"} {
				if c, b := call("GET", p, "", nil); c != 404 && c != 400 {
					t.Fatalf("%s must not be there: %d %.300s", p, c, b)
				}
			}
			if c, b := call("GET", "/api/v1/Contact", "", nil); c != 401 {
				t.Fatalf("a visitor: %d %.300s", c, b)
			}
			if c, b := call("GET", "/api/v1/App/user", "wrong-password", nil); c != 401 {
				t.Fatalf("a wrong password: %d %.300s", c, b)
			}
			var app struct {
				User     struct{ UserName, Type string }
				Settings struct{ SiteURL, TimeZone, Version string }
			}
			must(name, "GET", "/api/v1/App/user", nil, &app)
			if app.User.UserName != "admin" || app.User.Type != "admin" || app.Settings.TimeZone != "Europe/Berlin" || app.Settings.SiteURL != base {
				t.Fatalf("the admin and the settings: %+v", app)
			}
			t.Docker("exec", name, "sh", "-c", "echo '<?php echo 6*7;' > /var/lib/espocrm/client-custom/x.php")
			if _, b := call("GET", "/client/custom/x.php", "", nil); strings.Contains(string(b), "42") {
				t.Fatalf("PHP ran among the client files: %.100s", b)
			}
		}
		var account, contact, file struct{ ID string }
		fill := func(name string) {
			must(name, "POST", "/api/v1/Account", M{"name": "Köhler & Söhne"}, &account)
			must(name, "POST", "/api/v1/Contact", M{"firstName": "Jürgen", "lastName": "Smoke", "accountId": account.ID, "emailAddress": "juergen@quench-works.com"}, &contact)
			must(name, "POST", "/api/v1/Attachment", M{"name": "offer.txt", "type": "text/plain", "role": "Attachment", "relatedType": "Document", "field": "file", "file": "data:text/plain;base64," + base64.StdEncoding.EncodeToString([]byte("smoke offer"))}, &file)
			must(name, "POST", "/api/v1/Document", M{"name": "Offer", "fileId": file.ID, "status": "Active", "publishDate": "2026-12-30", "accountsIds": []string{account.ID}}, nil)
		}
		check := func(name string) {
			var c struct{ Name, AccountName, EmailAddress string }
			must(name, "GET", "/api/v1/Contact/"+contact.ID, nil, &c)
			if c.Name != "Jürgen Smoke" || c.AccountName != "Köhler & Söhne" || c.EmailAddress != "juergen@quench-works.com" {
				t.Fatalf("the contact: %+v", c)
			}
			if b := must(name, "GET", "/api/v1/Attachment/file/"+file.ID, nil, nil); string(b) != "smoke offer" {
				t.Fatalf("the file: %.200s", b)
			}
			t.waitFor(150, 3*time.Second, name, "the daemon ran no scheduled job", func() bool {
				var l struct {
					Total int
					List  []struct{ Status string }
				}
				must(name, "GET", "/api/v1/Job?maxSize=50&where%5B0%5D%5Btype%5D=equals&where%5B0%5D%5Battribute%5D=status&where%5B0%5D%5Bvalue%5D=Success", nil, &l)
				return len(l.List) > 0
			})
			if l := t.Logs(name); strings.Contains(l, pw) || strings.Contains(l, "Fatal error") {
				t.Fatalf("a password or a crash in the log:\n%s", l)
			}
		}

		vol := volume("data")
		name := t.Name("")
		start(name, vol, append(append([]string{}, conn...), "ESPOCRM_ADMIN_PASSWORD="+pw)...)
		fill(name)
		check(name)
		docker("rm", "-f", name)
		again := t.Name("again")
		start(again, vol, append(append([]string{}, conn...), "ESPOCRM_ADMIN_PASSWORD=Another-password-2026")...)
		check(again)
		docker("rm", "-f", again)

		my := t.Name("mysql")
		start(my, volume("data2"), "ESPOCRM_DATABASE_PLATFORM=Mysql", "ESPOCRM_DATABASE_HOST=maria", "ESPOCRM_DATABASE_NAME=espo", "ESPOCRM_DATABASE_USER=crm", "ESPOCRM_DATABASE_PASSWORD="+pw, "ESPOCRM_ADMIN_PASSWORD="+pw)
		fill(my)
		check(my)
		docker("rm", "-f", my)
		t.Logf("smoke test passed (espocrm %s: read-only boot on PostgreSQL and MariaDB, no web installer, sign-in, account, contact and file, scheduled jobs, restart; user %s)", t.Want, u)
	})
}
