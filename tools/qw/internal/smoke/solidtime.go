package smoke

import (
	"bytes"
	"encoding/base64"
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
	// On a read-only rootfs with PostgreSQL: no start without an admin, a key or a database; then registration is closed, the
	// admin signs in like a browser does, makes an API token, tracks two hours on a project, and reads them back as a sum and
	// as a CSV file. The queue worker adds the hours to the project and runs an import. All of it after a restart too, with
	// the same token. Checked as well: nothing is scheduled that reports to the makers.
	register("solidtime", func(t *T) {
		const base = "http://127.0.0.1:18089"
		const email, pw = "smoke@quench-works.com", "Smoke-Solidtime-2026"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db := t.Name("db")
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "-e", "POSTGRES_PASSWORD="+pw, "-e", "POSTGRES_USER=hours", "-e", "POSTGRES_DB=solid", leantimePostgres)
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := func(env ...string) []string {
			f := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/var/lib/solidtime", "-p", "127.0.0.1:18089:8080", "-e", "APP_URL=" + base}
			for _, e := range env {
				f = append(f, "-e", e)
			}
			return f
		}
		key := "APP_KEY=base64:UXVlbmNoS29lbFNtb2tlS2V5MDEyMzQ1Njc4OWFiYzA="
		conn := []string{"DB_HOST=db", "DB_DATABASE=solid", "DB_USERNAME=hours", "DB_PASSWORD=" + pw}
		admin := []string{"ADMIN_EMAIL=" + email, "ADMIN_PASSWORD=" + pw, "ADMIN_NAME=Smoke Söhne", "ADMIN_TIMEZONE=Europe/Berlin", "ADMIN_CURRENCY=CHF"}
		for want, env := range map[string][]string{
			"APP_KEY is not set":                 append(append([]string{}, conn...), admin...),
			"DB_HOST is not set":                 append([]string{key}, admin...),
			"set ADMIN_EMAIL and ADMIN_PASSWORD": append([]string{key}, conn...),
			"ADMIN_CURRENCY is not a currency":   append(append(append([]string{key}, conn...), admin...), "ADMIN_CURRENCY=XXQ"),
		} {
			if out, code := t.RunCode(flags(env...)); code == 0 || !strings.Contains(out, want) {
				t.Fatalf("a start that must fail with %q: exit %d\n%s", want, code, out)
			}
		}

		type M = map[string]any
		token := ""
		client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		// call sends JSON, with the API token when there is one, else like a browser with cookies
		call := func(method, path string, body any) (int, []byte) {
			var rd io.Reader
			if body != nil {
				b, _ := json.Marshal(body)
				rd = bytes.NewReader(b)
			}
			req, _ := http.NewRequest(method, base+path, rd)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json")
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			} else if client.Jar != nil {
				for _, c := range client.Jar.Cookies(req.URL) {
					if c.Name == "XSRF-TOKEN" {
						v, _ := url.QueryUnescape(c.Value)
						req.Header.Set("X-XSRF-TOKEN", v)
					}
				}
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
			c, b := call(method, path, body)
			if c < 200 || c > 299 {
				t.Fatalf("%s %s: %d\n%.1500s\n%s", method, path, c, b, t.Logs(name))
			}
			if into != nil {
				if err := json.Unmarshal(b, into); err != nil {
					t.Fatalf("%s %s: %v\n%.500s", method, path, err, b)
				}
			}
			return b
		}
		// browser starts a new session and returns the status of a sign-in
		browser := func(user, pass string) int {
			token = ""
			client.Jar, _ = cookiejar.New(nil)
			call("GET", "/login", nil)
			c, _ := call("POST", "/login", M{"email": user, "password": pass})
			return c
		}
		run := append(append([]string{key}, conn...), admin...)
		start := func(name string) {
			t.Start(name, flags(run...))
			t.WaitHTTP(base+"/health-check/up", 240, name)
			if c, b := call("GET", "/health-check/debug", nil); c != 200 {
				t.Fatalf("database and cache: %d %.500s", c, b)
			}
			if c := browser(email, "wrong-password"); c != 422 {
				t.Fatalf("a wrong password: %d", c)
			}
			c, b := call("POST", "/register", M{"name": "Eve", "email": "eve@quench-works.com", "password": pw, "password_confirmation": pw, "terms": true})
			if n := strings.TrimSpace(t.Docker("exec", "-e", "PGPASSWORD="+pw, db, "psql", "-h", "127.0.0.1", "-U", "hours", "-d", "solid", "-tAc", "select count(*) from users")); n != "1" {
				t.Fatalf("somebody registered (%d %.300s): %s users", c, b, n)
			}
			if c := browser(email, pw); c != 200 {
				t.Fatalf("sign-in: %d\n%s", c, t.Logs(name))
			}
			// the page of the web app, its script, and the admin panel with its styles
			page := string(must(name, "GET", "/dashboard", nil, nil))
			js := regexp.MustCompile(`/build/assets/[^"]+\.js`).FindString(page)
			if js == "" || len(must(name, "GET", js, nil, nil)) < 1000 {
				t.Fatalf("no script in the page: %q\n%.800s", js, page)
			}
			panel := string(must(name, "GET", "/admin", nil, nil))
			css := regexp.MustCompile(`/css/filament/[^"?]+\.css`).FindString(panel)
			if css == "" || len(must(name, "GET", css, nil, nil)) < 1000 {
				t.Fatalf("no styles in the admin panel: %q\n%.800s", css, panel)
			}
		}

		name := t.Name("")
		start(name)
		var tok struct {
			Data struct {
				Token string `json:"access_token"`
			}
		}
		must(name, "POST", "/api/v1/users/me/api-tokens", M{"name": "smoke"}, &tok)
		if tok.Data.Token == "" {
			t.Fatalf("no API token")
		}
		if out := t.Docker("exec", name, "php", "/var/www/solidtime/artisan", "schedule:list"); !strings.Contains(out, "export:prune") || strings.Contains(out, "self-host:telemetry") || strings.Contains(out, "self-host:check-for-update") {
			t.Fatalf("the schedule, which must not report to the makers:\n%s", out)
		}
		token = tok.Data.Token
		var mem struct {
			Data []struct {
				ID           string
				Organization struct{ ID, Currency string }
			}
		}
		must(name, "GET", "/api/v1/users/me/memberships", nil, &mem)
		if len(mem.Data) != 1 || mem.Data[0].Organization.Currency != "CHF" {
			t.Fatalf("memberships: %+v", mem)
		}
		org := "/api/v1/organizations/" + mem.Data[0].Organization.ID
		var proj struct{ Data struct{ ID string } }
		must(name, "POST", org+"/projects", M{"name": "Wände & Türen", "color": "#ef5350", "is_billable": true, "billable_rate": 12000, "client_id": nil}, &proj)
		day := time.Now().UTC().Truncate(24 * time.Hour).Add(-48 * time.Hour)
		at := func(h int) string { return day.Add(time.Duration(h) * time.Hour).Format("2006-01-02T15:04:05Z") }
		must(name, "POST", org+"/time-entries", M{"member_id": mem.Data[0].ID, "project_id": proj.Data.ID, "start": at(8), "end": at(10), "billable": true, "description": "Prüfung"}, nil)
		must(name, "POST", org+"/import", M{"type": "generic_projects", "data": base64.StdEncoding.EncodeToString([]byte("name,client,billable_default,is_public\nImported project,Big Company,true,true\n"))}, nil)

		check := func(name string) {
			t.waitFor(60, time.Second, name, "the queue worker did not add the hours and the import", func() bool {
				var l struct {
					Data []struct {
						Name  string
						Spent int `json:"spent_time"`
					}
				}
				must(name, "GET", org+"/projects", nil, &l)
				got := map[string]int{}
				for _, p := range l.Data {
					got[p.Name] = p.Spent
				}
				_, imported := got["Imported project"]
				return imported && got["Wände & Türen"] == 7200
			})
			span := "start=" + at(0) + "&end=" + at(24)
			var sum struct {
				Data struct{ Seconds, Cost int }
			}
			must(name, "GET", org+"/time-entries/aggregate?"+span, nil, &sum)
			if sum.Data.Seconds != 7200 || sum.Data.Cost != 24000 {
				t.Fatalf("the report: %+v", sum)
			}
			var file struct {
				URL string `json:"download_url"`
			}
			raw := must(name, "GET", org+"/time-entries/export?format=csv&"+span, nil, &file)
			p, err := url.Parse(file.URL)
			if err != nil || p.Path == "" {
				t.Fatalf("the export: %.500s", raw)
			}
			if b := must(name, "GET", p.RequestURI(), nil, nil); !bytes.Contains(b, []byte("Prüfung")) || !bytes.Contains(b, []byte("Wände & Türen")) {
				t.Fatalf("the CSV file:\n%.600s", b)
			}
		}
		check(name)
		if c, b := call("GET", org+"/time-entries/export?format=pdf&start="+at(0)+"&end="+at(24), nil); c < 400 || c >= 500 || !bytes.Contains(b, []byte("pdf_renderer_is_not_configured")) {
			t.Fatalf("PDF without Gotenberg: %d %.300s", c, b)
		}
		if l := t.Logs(name); strings.Contains(l, pw) || strings.Contains(l, tok.Data.Token) {
			t.Fatalf("a password or token is in the log")
		}
		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		token = tok.Data.Token
		check(again)
		docker("rm", "-f", again)
		t.Logf("smoke test passed (solidtime %s: read-only boot on PostgreSQL, closed registration, sign-in, admin panel, API token, two hours on a project as sum and CSV, queue worker, import, restart; user %s)", t.Want, u)
	})
}
