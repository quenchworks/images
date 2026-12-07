package smoke

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var dwHidden = regexp.MustCompile(`<input[^>]*type="hidden"[^>]*>`)
var dwAttr = regexp.MustCompile(`(name|value)="([^"]*)"`)

// dwForm returns the hidden inputs of a DokuWiki page (sectok, date, changecheck and friends).
func dwForm(page string) url.Values {
	v := url.Values{}
	for _, in := range dwHidden.FindAllString(page, -1) {
		var name, val string
		for _, m := range dwAttr.FindAllStringSubmatch(in, -1) {
			if m[1] == "name" {
				name = m[2]
			} else {
				val = m[2]
			}
		}
		if name != "" {
			v.Set(name, val)
		}
	}
	return v
}

func init() {
	// On a read-only rootfs with /var/lib/dokuwiki on a volume: the wiki renders, conf/ and data/ are not served,
	// a wrong password is refused, the admin from DOKUWIKI_ADMIN_* signs in and saves a page through the edit
	// form, and after a restart the page and the account are still there.
	register("dokuwiki", func(t *T) {
		const base = "http://127.0.0.1:18168"
		const pw = "Smoke-Doku-2026x"
		u := t.User("1001")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/var/lib/dokuwiki", "-p", "127.0.0.1:18168:8080",
			"-e", "DOKUWIKI_ADMIN_USER=admin", "-e", "DOKUWIKI_ADMIN_PASSWORD=" + pw}
		var c *http.Client
		get := func(path string) (int, string) {
			r, err := c.Get(base + path)
			if err != nil {
				return 0, err.Error()
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, string(b)
		}
		post := func(path string, v url.Values) string {
			r, err := c.PostForm(base+path, v)
			if err != nil {
				t.Fatalf("POST %s: %v", path, err)
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return string(b)
		}
		login := func(pass string) bool {
			jar, _ := cookiejar.New(nil)
			c = &http.Client{Jar: jar, Timeout: 30 * time.Second}
			_, page := get("/doku.php?id=start&do=login")
			f := dwForm(page)
			f.Set("u", "admin")
			f.Set("p", pass)
			f.Set("do", "login")
			return strings.Contains(post("/doku.php?id=start", f), "do=logout")
		}
		start := func(name string) {
			t.Start(name, flags)
			t.Contains(t.WaitHTTP(base+"/doku.php", 90, name), "DokuWiki", "the start page")
		}
		name := t.Name("")
		start(name)
		c = &http.Client{Timeout: 30 * time.Second}
		for _, p := range []string{"/conf/users.auth.php", "/data/pages/wiki/welcome.txt", "/install.php"} {
			if code, _ := get(p); code != http.StatusNotFound {
				t.Fatalf("%s answered %d, want 404", p, code)
			}
		}
		if login("wrong-password-1") {
			t.Fatalf("a wrong password signed in")
		}
		if !login(pw) {
			t.Fatalf("the admin did not sign in:\n%s", t.Logs(name))
		}
		_, edit := get("/doku.php?id=smoke&do=edit")
		f := dwForm(edit)
		if f.Get("sectok") == "" {
			t.Fatalf("no edit form for the admin")
		}
		f.Set("id", "smoke")
		f.Set("wikitext", "quench-smoke-ok")
		f.Set("summary", "smoke")
		f.Set("do[save]", "1")
		post("/doku.php?id=smoke", f)
		_, page := get("/doku.php?id=smoke")
		t.Contains(page, "quench-smoke-ok", "the saved page")
		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		if !login(pw) {
			t.Fatalf("the admin did not sign in after a restart")
		}
		_, page = get("/doku.php?id=smoke")
		t.Contains(page, "quench-smoke-ok", "the page after a restart")
		t.Logf("smoke test passed (dokuwiki %s: read-only boot, conf/data/install.php not served, wrong password refused, admin saved a page through the edit form, page and account kept across a restart; user %s)", t.Want, u)
	})
}
