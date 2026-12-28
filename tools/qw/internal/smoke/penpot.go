package smoke

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs with our postgresql and valkey, assets on a volume: the RPC API answers, a new profile
	// registers (prepare + register, email verification off) and logs in, and a wrong password is refused.
	register("penpot-backend", func(t *T) {
		const base = "http://127.0.0.1:18102"
		const pw, dbpw = "Smoke-Penpot-2026!", "smoke-db-pass"
		t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		pg, kv := t.Name("pg"), t.Name("kv")
		t.Cleanup(func() { docker("rm", "-f", pg, kv) })
		t.Docker("run", "-d", "--name", pg, "--network", net, "-e", "POSTGRES_PASSWORD="+dbpw, "-e", "POSTGRES_DB=penpot", "ghcr.io/quenchworks/images/postgresql:18.7")
		t.Docker("run", "-d", "--name", kv, "--network", net, "ghcr.io/quenchworks/images/valkey:9.1.3", "--requirepass", "kvpw")
		t.waitCount(pg, "ready to accept connections", 2, 60)
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/opt/data/assets",
			"-e", "PENPOT_DATABASE_URI=postgresql://" + pg + "/penpot", "-e", "PENPOT_DATABASE_USERNAME=postgres",
			"-e", "PENPOT_DATABASE_PASSWORD=" + dbpw, "-e", "PENPOT_REDIS_URI=redis://:kvpw@" + kv + "/0",
			"-e", "PENPOT_PUBLIC_URI=http://localhost:9001", "-e", "PENPOT_SECRET_KEY=smoke-secret-key-not-for-production-0123456789",
			"-e", "PENPOT_FLAGS=enable-registration enable-login-with-password disable-email-verification disable-admin-console",
			"-p", "127.0.0.1:18102:6060"})

		c := &http.Client{Timeout: 30 * time.Second}
		rpc := func(method, body string) (int, []byte) {
			req, _ := http.NewRequest("POST", base+"/api/main/methods/"+method, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json") // the default answer is Transit
			r, err := c.Do(req)
			if err != nil {
				return 0, []byte(err.Error())
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, b
		}
		// get-profile answers anonymously once migrations ran and the RPC layer is up
		t.waitFor(120, 2*time.Second, name, "the RPC API never answered", func() bool {
			code, _ := rpc("get-profile", "{}")
			return code == http.StatusOK
		})

		code, b := rpc("prepare-register-profile", `{"fullname":"Smoke","email":"smoke@example.com","password":"`+pw+`"}`)
		var prep struct {
			Token string `json:"token"`
		}
		if code != http.StatusOK || json.Unmarshal(b, &prep) != nil || prep.Token == "" {
			t.Fatalf("prepare-register-profile: %d %.300s\n%s", code, b, t.Logs(name))
		}
		if code, b := rpc("register-profile", `{"token":"`+prep.Token+`"}`); code != http.StatusOK {
			t.Fatalf("register-profile: %d %.300s\n%s", code, b, t.Logs(name))
		}
		if code, b := rpc("login-with-password", `{"email":"smoke@example.com","password":"`+pw+`"}`); code != http.StatusOK || !strings.Contains(string(b), "smoke@example.com") {
			t.Fatalf("login: %d %.300s", code, b)
		}
		if code, _ := rpc("login-with-password", `{"email":"smoke@example.com","password":"wrong-password-1"}`); code < 400 {
			t.Fatalf("a wrong password answered %d", code)
		}
	})
	// Read-only with only /tmp writable: the app shell, its WebAssembly renderer and the generated config.js
	// (flags and public URI from the environment) are served, and /api reaches the backend named in
	// PENPOT_BACKEND_URI, here a busybox httpd standing in for it.
	register("penpot-frontend", func(t *T) {
		const base = "http://127.0.0.1:18103"
		t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		be := t.Name("be")
		t.Cleanup(func() { docker("rm", "-f", be) })
		bb := envOr("BUSYBOX_IMAGE", "ghcr.io/quenchworks/images/busybox@sha256:041302c8da3a2e182ecc2eac3c56c4f47a13c03cc284d255489c0be741893b64")
		t.Docker("run", "-d", "--name", be, "--network", net, "--entrypoint", "sh", bb, "-c",
			"mkdir -p /tmp/www/api && echo smoke-backend > /tmp/www/api/ping && exec httpd -f -p 6060 -h /tmp/www")
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net,
			"-e", "PENPOT_BACKEND_URI=http://" + be + ":6060", "-e", "PENPOT_FLAGS=enable-smoke-flag",
			"-e", "PENPOT_PUBLIC_URI=http://penpot.example.com", "-p", "127.0.0.1:18103:8080"})
		if b := t.WaitHTTP(base+"/", 60, name); !strings.Contains(b, "<html") {
			t.Fatalf("/ is not the app shell: %.200s", b)
		}
		if code, b := Get(base + "/js/config.js"); code != http.StatusOK || !strings.Contains(b, `penpotFlags = "enable-smoke-flag disable-admin-console"`) || !strings.Contains(b, "http://penpot.example.com") {
			t.Fatalf("config.js: %d %.300s", code, b)
		}
		r, err := http.Get(base + "/js/render-wasm.wasm")
		if err != nil || r.StatusCode != http.StatusOK || r.Header.Get("Content-Type") != "application/wasm" {
			t.Fatalf("render-wasm.wasm: %v %v", err, r)
		}
		r.Body.Close()
		if code, b := Get(base + "/api/ping"); code != http.StatusOK || !strings.Contains(b, "smoke-backend") {
			t.Fatalf("/api did not reach the backend: %d %.200s\n%s", code, b, t.Logs(name))
		}
		// upstream's security headers, with the hashes of the inline scripts
		h, err := http.Get(base + "/")
		if err != nil {
			t.Fatalf("/: %v", err)
		}
		h.Body.Close()
		if h.Header.Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(h.Header.Get("Content-Security-Policy-Report-Only"), "'sha256-") {
			t.Fatalf("the security headers are missing: %v", h.Header)
		}
	})
}
