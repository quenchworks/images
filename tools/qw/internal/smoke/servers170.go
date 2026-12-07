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
	// On a read-only rootfs with /var/lib/heimdall on a volume (SQLite): the first start migrates and the admin
	// gets the password from HEIMDALL_ADMIN_PASSWORD, so the dashboard asks for it; a wrong password is refused,
	// the right one opens the dashboard, an item added through the form shows on it, and after a restart the
	// item and the password are still there.
	register("heimdall", func(t *T) {
		const base = "http://127.0.0.1:18170"
		const pw = "Smoke-Heimdall-2026x"
		u := t.User("1001")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/var/lib/heimdall", "-p", "127.0.0.1:18170:8080",
			"-e", "APP_KEY=base64:c21va2Uta2V5LXF1ZW5jaHdvcmtzLTAxMjM0NTY3ODk=", "-e", "HEIMDALL_ADMIN_PASSWORD=" + pw}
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
			c = &http.Client{Jar: jar, Timeout: 60 * time.Second}
			do("GET", "/userselect/1", nil)
			_, page := do("GET", "/login", nil)
			f := dwForm(page)
			f.Set("password", pass)
			do("POST", "/login", f)
			p, _ := do("GET", "/items", nil)
			return p == "/items"
		}
		name := t.Name("")
		t.Start(name, flags)
		t.WaitHTTP(base+"/login", 120, name)
		jar, _ := cookiejar.New(nil)
		c = &http.Client{Jar: jar, Timeout: 60 * time.Second}
		if p, _ := do("GET", "/items", nil); p == "/items" {
			t.Fatalf("the admin pages opened without a password")
		}
		if login("wrong-password-1") {
			t.Fatalf("a wrong password signed in")
		}
		if !login(pw) {
			t.Fatalf("the admin did not sign in:\n%s", t.Logs(name))
		}
		_, form := do("GET", "/items/create", nil)
		f := dwForm(form)
		if f.Get("_token") == "" {
			t.Fatalf("no item form")
		}
		f.Set("title", "Quench Smoke Tile")
		f.Set("url", "https://quench-works.com")
		f.Set("colour", "#222222")
		f.Set("pinned", "1")
		f.Set("tags[]", "0") // the Home dashboard
		do("POST", "/items", f)
		_, dash := do("GET", "/", nil)
		t.Contains(dash, "Quench Smoke Tile", "the dashboard with the new item")
		docker("rm", "-f", name)
		again := t.Name("again")
		t.Start(again, flags)
		t.WaitHTTP(base+"/login", 120, again)
		if !login(pw) {
			t.Fatalf("the admin did not sign in after a restart:\n%s", t.Logs(again))
		}
		_, dash = do("GET", "/", nil)
		t.Contains(dash, "Quench Smoke Tile", "the dashboard after a restart")
		t.Logf("smoke test passed (heimdall %s: read-only boot on SQLite, admin pages closed without the password, wrong password refused, item added through the form shows on the dashboard and survives a restart; user %s)", t.Want, u)
	})
}
