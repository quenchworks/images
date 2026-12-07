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
	// On a read-only rootfs with /var/lib/davis on a volume (SQLite): the migrations run at start, the web admin
	// refuses a wrong password, the admin from ADMIN_LOGIN/ADMIN_PASSWORD creates a DAV user through the form,
	// CalDAV refuses a wrong password and stores an event in the user's default calendar, and after a restart
	// the event is still there.
	register("davis", func(t *T) {
		const base = "http://127.0.0.1:18169"
		const admin = "Smoke-Admin-2026x"
		const user, pw = "smoke", "Smoke-Davis-2026"
		const cal = base + "/dav/calendars/smoke/default/"
		const event = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//QuenchWorks//smoke//EN\r\nBEGIN:VEVENT\r\nUID:quench-smoke-davis\r\nDTSTAMP:20261207T000000Z\r\nDTSTART:20261208T100000Z\r\nDTEND:20261208T110000Z\r\nSUMMARY:Quench smoke\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
		u := t.User("1001")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/var/lib/davis", "-p", "127.0.0.1:18169:8080",
			"-e", "APP_SECRET=smoke-secret-0123456789abcdef", "-e", "ADMIN_LOGIN=admin", "-e", "ADMIN_PASSWORD=" + admin}
		propfind := map[string]string{"Depth": "0", "Content-Type": "application/xml"}
		var c *http.Client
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
			jar, _ := cookiejar.New(nil)
			c = &http.Client{Jar: jar, Timeout: 30 * time.Second}
			_, page := do("GET", "/login", nil)
			f := dwForm(page)
			f.Set("_username", "admin")
			f.Set("_password", pass)
			do("POST", "/login", f)
			p, _ := do("GET", "/users/new", nil)
			return p == "/users/new"
		}
		name := t.Name("")
		t.Start(name, flags)
		t.WaitHTTP(base+"/login", 120, name)
		if login("wrong-password-1") {
			t.Fatalf("a wrong admin password signed in")
		}
		if !login(admin) {
			t.Fatalf("the admin did not sign in:\n%s", t.Logs(name))
		}
		_, form := do("GET", "/users/new", nil)
		f := dwForm(form)
		if f.Get("user[_token]") == "" {
			t.Fatalf("no user form for the admin")
		}
		f.Set("user[username]", user)
		f.Set("user[displayName]", "Smoke")
		f.Set("user[email]", "smoke@example.invalid")
		f.Set("user[password][first]", pw)
		f.Set("user[password][second]", pw)
		do("POST", "/users/new", f)
		if code, body := baikalDo("PROPFIND", cal, user, pw, "", propfind); code != 207 {
			t.Fatalf("PROPFIND on the new user's calendar: %d %s\n%s", code, body, t.Logs(name))
		}
		if code, _ := baikalDo("PROPFIND", cal, user, "wrong-password-1", "", propfind); code != http.StatusUnauthorized {
			t.Fatalf("a wrong DAV password got %d, want 401", code)
		}
		if code, body := baikalDo("PUT", cal+"smoke.ics", user, pw, event, map[string]string{"Content-Type": "text/calendar"}); code != http.StatusCreated && code != http.StatusNoContent {
			t.Fatalf("PUT event: %d %s", code, body)
		}
		docker("rm", "-f", name)
		again := t.Name("again")
		t.Start(again, flags)
		t.WaitHTTP(base+"/login", 120, again)
		if code, body := baikalDo("GET", cal+"smoke.ics", user, pw, "", nil); code != http.StatusOK || !strings.Contains(body, "quench-smoke-davis") {
			t.Fatalf("GET event after a restart: %d %q", code, body)
		}
		t.Logf("smoke test passed (davis %s: read-only boot on SQLite, wrong admin password refused, DAV user created through the admin form, wrong DAV password refused, CalDAV event stored and read back after a restart; user %s)", t.Want, u)
	})
}
