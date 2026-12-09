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

var yamtrackCSRF = regexp.MustCompile(`name="csrfmiddlewaretoken" value="([^"]+)"`)

// yamtrackClient is a cookie-keeping client that does not follow redirects, so a form POST reports its own status.
func yamtrackClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// yamtrackForm loads a Django form page for its CSRF token, posts fields with it, and returns the POST's status.
func yamtrackForm(c *http.Client, page string, fields url.Values) int {
	r, err := c.Get(page)
	if err != nil {
		return 0
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	m := yamtrackCSRF.FindStringSubmatch(string(b))
	if m == nil {
		return -1
	}
	fields.Set("csrfmiddlewaretoken", m[1])
	r, err = c.PostForm(page, fields)
	if err != nil {
		return 0
	}
	r.Body.Close()
	return r.StatusCode
}

func init() {
	// Read-only root, nonroot, SQLite on a volume, Valkey as the broker and cache. Without SECRET the image refuses
	// to start (upstream would fall back to a published key). With it: /health/ passes (database, cache, Redis and a
	// Celery worker ping, so all four supervisord programs are up), a user signs up through the real form, the About
	// page reports the version, nginx serves the collected static files, a wrong password is refused, and the account
	// signs in again after a restart on the same volume.
	register("yamtrack", func(t *T) {
		const base = "http://127.0.0.1:18202"
		const user, pw = "quench", "Quench-Smoke-2026-pw"
		u := t.User("1001")
		if out, err := docker("run", "--rm", "--read-only", "--tmpfs", "/tmp:rw,mode=1777", t.Image); err == nil || !strings.Contains(out, "set SECRET") {
			t.Fatalf("the image started without SECRET (err %v):\n%s", err, out)
		}
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		kv := t.Name("valkey")
		t.Docker("run", "-d", "--name", kv, "--network", net, "--network-alias", "redis", "ghcr.io/quenchworks/images/valkey:9.2.1",
			"--protected-mode", "no", "--save", "")
		t.Cleanup(func() { docker("rm", "-f", kv) })
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/var/lib/yamtrack",
			"-p", "127.0.0.1:18202:8000", "-e", "SECRET=quench-smoke-secret-0123456789abcdef0123456789", "-e", "REDIS_URL=redis://redis:6379"}
		start := func(name string) {
			t.Start(name, flags)
			for i := 0; i < 150; i++ {
				if c, _ := Get(base + "/health/"); c == http.StatusOK {
					return
				}
				time.Sleep(2 * time.Second)
			}
			_, body := Get(base + "/health/")
			t.Fatalf("yamtrack /health/ did not pass:\n%s\n%s", body, t.Logs(name))
		}
		name := t.Name("")
		start(name)
		c := yamtrackClient()
		if s := yamtrackForm(c, base+"/accounts/signup/", url.Values{"username": {user}, "password1": {pw}, "password2": {pw}}); s != http.StatusFound {
			t.Fatalf("sign-up answered %d, want 302\n%s", s, t.Logs(name))
		}
		r, err := c.Get(base + "/settings/about")
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatalf("the About page after sign-up: %v %v", err, r)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		t.Contains(string(b), t.Want, "the version on the About page")
		if s, _ := Get(base + "/static/css/main.css"); s != http.StatusOK {
			t.Fatalf("nginx did not serve a collected static file: %d", s)
		}
		if s := yamtrackForm(yamtrackClient(), base+"/accounts/login/", url.Values{"login": {user}, "password": {"wrong-password-1"}}); s == http.StatusFound {
			t.Fatalf("a wrong password signed in")
		}
		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		if s := yamtrackForm(yamtrackClient(), base+"/accounts/login/", url.Values{"login": {user}, "password": {pw}}); s != http.StatusFound {
			t.Fatalf("sign-in after a restart answered %d, want 302\n%s", s, t.Logs(again))
		}
		t.Logf("smoke test passed (yamtrack %s: refuses to start without SECRET, read-only boot on SQLite + Valkey, health with a Celery ping, sign-up, version on the About page, static files, wrong password refused, account kept across a restart; user %s)", t.Want, u)
	})
}
