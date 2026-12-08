package smoke

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs: the launcher runs the SQLite migrations, starts nginx, Valkey and Next, and keeps
	// AUTH_SECRET / SECRET_ENCRYPTION_KEY on the volume. Onboarding needs a claim cookie (tRPC refuses without it),
	// creates the first admin once (a second try is refused), and the admin signs in with the password (a wrong one is
	// refused). A restart keeps the database and the session secret: the old session cookie still works.
	register("homarr", func(t *T) {
		const base = "http://127.0.0.1:18175"
		const pw = "Smoke-Homarr-2026!"
		u := t.User("1001")
		data := t.Name("data")
		t.Docker("volume", "create", data)
		t.Cleanup(func() { docker("volume", "rm", data) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--tmpfs", "/app/apps/nextjs/.next/cache:rw,uid=1001",
			"-p", "127.0.0.1:18175:7575", "-v", data + ":/appdata"}
		up := func(name string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/api/health/live", 180, name)
		}
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar, Timeout: 30 * time.Second, Transport: noKeepAlive(),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		do := func(method, path, ctype, body string) (int, string) {
			req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
			if ctype != "" {
				req.Header.Set("Content-Type", ctype)
			}
			r, err := cl.Do(req)
			if err != nil {
				return 0, err.Error()
			}
			defer r.Body.Close()
			b := new(strings.Builder)
			buf := make([]byte, 32<<10)
			for {
				n, err := r.Body.Read(buf)
				b.Write(buf[:n])
				if err != nil {
					break
				}
			}
			return r.StatusCode, b.String()
		}
		trpc := func(proc, input string) (int, string) {
			return do("POST", "/api/trpc/"+proc, "application/json", `{"json":`+input+`}`)
		}
		step := func() string {
			_, b := do("GET", "/api/trpc/onboard.currentStep", "", "")
			return t.Match(b, `"current":"([a-z]+)"`, "onboarding step")
		}
		name := t.Name("")
		up(name)
		if s := step(); s != "start" {
			t.Fatalf("fresh install onboarding step %q, want start", s)
		}
		if c, _ := trpc("onboard.nextStep", "null"); c == http.StatusOK {
			t.Fatalf("onboarding advanced without a claim")
		}
		if c, b := do("POST", "/api/onboarding/claim", "", ""); c != http.StatusOK {
			t.Fatalf("onboarding claim: %d %s", c, b)
		}
		if c, b := trpc("onboard.nextStep", "null"); c != http.StatusOK {
			t.Fatalf("onboard.nextStep: %d %s", c, b[:min(300, len(b))])
		}
		admin := `{"username":"admin","password":"` + pw + `","confirmPassword":"` + pw + `"}`
		if c, b := trpc("user.initUser", admin); c != http.StatusOK {
			t.Fatalf("user.initUser: %d %s\n%s", c, b[:min(400, len(b))], t.Logs(name))
		}
		if c, _ := trpc("user.initUser", strings.Replace(admin, `"admin"`, `"mallory"`, 1)); c == http.StatusOK {
			t.Fatalf("a second initial admin was created")
		}
		login := func(pass string) bool {
			_, b := do("GET", "/api/auth/csrf", "", "")
			tok := t.Match(b, `"csrfToken":"([^"]+)"`, "csrf token")
			form := url.Values{"csrfToken": {tok}, "name": {"admin"}, "password": {pass}}
			do("POST", "/api/auth/callback/credentials", "application/x-www-form-urlencoded", form.Encode())
			_, s := do("GET", "/api/auth/session", "", "")
			return strings.Contains(s, `"name":"admin"`)
		}
		if login("not-the-password") {
			t.Fatalf("a wrong password signed in")
		}
		if !login(pw) {
			t.Fatalf("admin password sign-in failed\n%s", t.Logs(name))
		}
		logs := t.Logs(name)
		if !regexp.MustCompile(`(?i)valkey|ready to accept connections`).MatchString(logs) {
			t.Fatalf("internal Valkey did not start:\n%s", logs)
		}
		docker("rm", "-f", name)
		up(t.Name("again"))
		if s := step(); s == "start" || s == "user" {
			t.Fatalf("onboarding reset after a restart: step %q", s)
		}
		if _, s := do("GET", "/api/auth/session", "", ""); !strings.Contains(s, `"name":"admin"`) {
			t.Fatalf("session lost after a restart (AUTH_SECRET not kept): %s", s)
		}
		t.Logf("smoke test passed (homarr %s: read-only boot through migrations, nginx, Valkey and Next on 7575; onboarding refused without a claim, first admin created once, password sign-in (wrong one refused); a restart keeps the DB and the session; user %s)", t.Want, u)
	})
}
