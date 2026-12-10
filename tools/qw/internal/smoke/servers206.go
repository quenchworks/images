package smoke

import (
	"encoding/json"
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot, /config on a volume. Checks: /health answers, the UI is served, setup creates the admin
	// and completes, a protected endpoint refuses no token and a wrong password is refused, login returns a token that
	// reads the status (with the release version) and the general config, and the account survives a restart.
	register("cleanuparr", func(t *T) {
		const base = "http://127.0.0.1:18217"
		const user, pw = "admin", "Smoke-Cleanuparr-2026"
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		name := t.Name("")
		start := func() {
			t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/config", "-p", "127.0.0.1:18217:11011"})
			t.WaitHTTP(base+"/health", 180, name)
		}
		start()
		if _, page := Get(base + "/"); !strings.Contains(strings.ToLower(page), "<app-root") {
			t.Fatalf("the UI is not served at /: %.200s", page)
		}
		js := map[string]string{"Content-Type": "application/json"}
		if c, b := DoH("POST", base+"/api/auth/setup/account", `{"username":"`+user+`","password":"`+pw+`"}`, js); c != 201 {
			t.Fatalf("setup/account: %d %.300s\n%s", c, b, t.Logs(name))
		}
		if c, b := DoH("POST", base+"/api/auth/setup/complete", "", js); c != 200 {
			t.Fatalf("setup/complete: %d %.300s", c, b)
		}
		if c, _ := DoH("GET", base+"/api/configuration/general", "", nil); c != 401 {
			t.Fatalf("general config without a token: %d, want 401", c)
		}
		login := func(p string) (int, string) {
			c, b := DoH("POST", base+"/api/auth/login", `{"username":"`+user+`","password":"`+p+`"}`, js)
			if c != 200 {
				return c, ""
			}
			var r struct {
				Tokens struct {
					AccessToken string `json:"accessToken"`
				} `json:"tokens"`
			}
			_ = json.Unmarshal([]byte(b), &r)
			return c, r.Tokens.AccessToken
		}
		if c, _ := login("wrong-password-123"); c != 401 {
			t.Fatalf("login with a wrong password: %d, want 401", c)
		}
		time.Sleep(3 * time.Second) // a failed login locks the account for 2s
		check := func() {
			c, tok := login(pw)
			if c != 200 || tok == "" {
				t.Fatalf("login: %d, token %q\n%s", c, tok, t.Logs(name))
			}
			auth := map[string]string{"Authorization": "Bearer " + tok}
			if c, b := DoH("GET", base+"/api/status", "", auth); c != 200 || (t.Want != "" && !strings.Contains(b, t.Want)) {
				t.Fatalf("status: %d %.300s, want version %s", c, b, t.Want)
			}
			if c, b := DoH("GET", base+"/api/configuration/general", "", auth); c != 200 {
				t.Fatalf("general config with the token: %d %.300s", c, b)
			}
		}
		check()
		t.Docker("rm", "-f", name)
		start()
		check()
		t.Logf("smoke test passed (cleanuparr %s: read-only root, UI, setup, token required, wrong password refused, version, account kept across a restart)", t.Want)
	})
}
