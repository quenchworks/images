package smoke

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"regexp"
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot, /config on a volume, as the chart runs it. Checks: liveness, the web UI, first-user
	// onboarding, a login whose session reads /api/config with the release version, a wrong password refused, and
	// after a restart the same user still logs in (config.toml and the database persisted).
	register("autobrr", func(t *T) {
		const base = "http://127.0.0.1:18211"
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/config", "-p", "127.0.0.1:18211:7474"}
		start := func(name string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/api/healthz/liveness", 90, name)
		}
		name := t.Name("")
		start(name)

		if _, page := Get(base + "/"); !strings.Contains(strings.ToLower(page), "<!doctype html") {
			t.Fatalf("the web UI is not served:\n%.300s", page)
		}
		const user, pass = "smoke", "Smoke-pass-2026!"
		if c, b := Post(base+"/api/auth/onboard", "application/json", `{"username":"`+user+`","password":"`+pass+`"}`); c != 204 && c != 200 {
			t.Fatalf("onboarding: %d %.300s", c, b)
		}
		login := func(p string) (*http.Client, int) {
			jar, _ := cookiejar.New(nil)
			cl := &http.Client{Jar: jar, Timeout: 30 * time.Second}
			resp, err := cl.Post(base+"/api/auth/login", "application/json", strings.NewReader(`{"username":"`+user+`","password":"`+p+`"}`))
			if err != nil {
				t.Fatalf("login: %v", err)
			}
			resp.Body.Close()
			return cl, resp.StatusCode
		}
		cl, c := login(pass)
		if c != 204 && c != 200 {
			t.Fatalf("login with the onboarded user: %d\n%s", c, t.Logs(name))
		}
		resp, err := cl.Get(base + "/api/config")
		if err != nil {
			t.Fatalf("config: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("/api/config with the session: %d %.300s", resp.StatusCode, body)
		}
		if t.Want != "" {
			t.Match(string(body), `"version":\s*"v?`+regexp.QuoteMeta(t.Want)+`"`, "config version")
		}
		if _, c := login("wrong-password"); c == 200 || c == 204 {
			t.Fatalf("a wrong password logged in")
		}
		if c, _ := Get(base + "/api/config"); c == 200 {
			t.Fatalf("/api/config answered without a session")
		}

		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		if _, c := login(pass); c != 204 && c != 200 {
			t.Fatalf("the user did not survive a restart: %d", c)
		}
		t.Logf("smoke test passed (autobrr %s: read-only root on /config, web UI, onboarding, session login, version, wrong password refused, kept across a restart)", t.Want)
	})
}
