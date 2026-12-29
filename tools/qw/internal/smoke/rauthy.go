package smoke

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	// On a read-only root with a config file and the embedded database on a volume: the empty passkey dataset is
	// read, the UI is served, an API key lists the first admin and a wrong one is refused, a client gets a signed
	// token and a wrong secret does not, and all of it still works after a restart.
	register("rauthy", func(t *T) {
		t.User("1001")
		t.WantVersion(t.RunAny("--version"))
		secret := hexRand(32)
		dir := t.TempDir()
		write := func(name, s string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
				t.Fatalf("%v", err)
			}
		}
		write("api_keys.json", `[{"name":"smoke","secret":{"Plain":"`+secret+`"},"access":[{"group":"Users","access_rights":["read"]}]}]`)
		write("clients.json", `[{"id":"smoke","secret":{"Plain":"`+secret+`"},"redirect_uris":["http://localhost:18140/cb"],"enabled":true,
"flows_enabled":["client_credentials"],"access_token_alg":"EdDSA","id_token_alg":"EdDSA","auth_code_lifetime":60,
"access_token_lifetime":600,"scopes":["openid"],"default_scopes":["openid"],"force_mfa":false}]`)
		write("config.toml", `[bootstrap]
admin_email = "smoke@example.com"
password_plain = "Quench-Smoke-2026-xx"
bootstrap_dir = "/bootstrap"
[cluster]
node_id = 1
nodes = ["1 localhost:8100 localhost:8200"]
secret_raft = "`+hexRand(16)+`"
secret_api = "`+hexRand(16)+`"
[email]
rauthy_admin_email = "smoke@example.com"
[encryption]
keys = ["smoke1/MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="]
key_active = "smoke1"
[server]
scheme = "http"
pub_url = "localhost:18140"
[webauthn]
rp_id = "localhost"
rp_origin = "http://localhost:18140"
`)
		app, vol := t.Name(""), t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		t.Start(app, []string{"--read-only", "--tmpfs", "/tmp", "-v", vol + ":/app/data", "-v", filepath.Join(dir, "config.toml") + ":/app/config.toml:ro",
			"-v", dir + ":/bootstrap:ro", "-p", "127.0.0.1:18140:8080"})
		const base = "http://127.0.0.1:18140/auth/v1"
		check := func(when string) {
			t.waitFor(90, time.Second, app, "health never answered "+when, func() bool { c, _ := Get(base + "/health"); return c == 200 })
			if c, b := Get(base + "/"); c != 200 || !strings.Contains(strings.ToLower(b), "<!doctype html") {
				t.Fatalf("UI %s: %d %.200s", when, c, b)
			}
			if c, b, _ := psiDo("GET", base+"/users", "", map[string]string{"Authorization": "API-Key smoke$" + secret}); c != 200 && c != 206 || !strings.Contains(b, "smoke@example.com") {
				t.Fatalf("users with the API key %s: %d %.300s", when, c, b)
			}
			for _, h := range []map[string]string{nil, {"Authorization": "API-Key smoke$" + hexRand(32)}} {
				if c, _, _ := psiDo("GET", base+"/users", "", h); c != 401 && c != 403 {
					t.Fatalf("users without a valid key %s: %d", when, c)
				}
			}
			token := func(pw string) (int, string) {
				c, b, _ := psiDo("POST", base+"/oidc/token", url.Values{"grant_type": {"client_credentials"}, "client_id": {"smoke"}, "client_secret": {pw}}.Encode(),
					map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
				return c, b
			}
			c, b := token(secret)
			var tok struct {
				AccessToken string `json:"access_token"`
			}
			if c != 200 || json.Unmarshal([]byte(b), &tok) != nil || strings.Count(tok.AccessToken, ".") != 2 {
				t.Fatalf("token %s: %d %.300s", when, c, b)
			}
			if c, b := token(hexRand(32)); c < 400 || c >= 500 {
				t.Fatalf("a wrong client secret %s: %d %.300s", when, c, b)
			}
		}
		check("on the first start")
		t.WaitLog(app, "Seeded FIDO MDS dataset no. 0: 0 entries", 5)
		if c, b := Get(base + "/.well-known/openid-configuration"); c != 200 || !strings.Contains(b, `"issuer":"http://localhost:18140/auth/v1`) {
			t.Fatalf("discovery: %d %.300s", c, b)
		}
		t.Docker("restart", app)
		check("after a restart")
	})
}
