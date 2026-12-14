package smoke

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs (only /tmp writable) with our postgresql and a password-protected valkey, storage on a
	// volume: the first workspace setup works and a second is refused, a wrong password is refused, login sets the
	// session cookie, a page created in the default space is listed back, and the client is served with its runtime
	// config injected (the index.html the server writes through the /tmp link).
	register("docmost", func(t *T) {
		const base = "http://127.0.0.1:18132"
		const pw, dbpw = "Smoke-Docmost-2026!", "smoke-db-pass"
		t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		pg, kv := t.Name("pg"), t.Name("kv")
		t.Cleanup(func() { docker("rm", "-f", pg, kv) })
		t.Docker("run", "-d", "--name", pg, "--network", net, "-e", "POSTGRES_PASSWORD="+dbpw, "-e", "POSTGRES_USER=docmost",
			"-e", "POSTGRES_DB=docmost_db", "ghcr.io/quenchworks/images/postgresql:18.7")
		t.Docker("run", "-d", "--name", kv, "--network", net, "ghcr.io/quenchworks/images/valkey:9.1.3", "--requirepass", "kvpw")
		t.waitCount(pg, "ready to accept connections", 2, 60)
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/app/data/storage",
			"-e", "APP_URL=" + base, "-e", "APP_SECRET=quench-smoke-app-secret-0123456789abcdef",
			"-e", "DATABASE_URL=postgresql://docmost:" + dbpw + "@" + pg + ":5432/docmost_db",
			"-e", "REDIS_URL=redis://:kvpw@" + kv + ":6379", "-p", "127.0.0.1:18132:3000"})
		t.WaitHTTP(base+"/api/health", 120, name)

		jar, _ := cookiejar.New(nil)
		c := &http.Client{Timeout: 30 * time.Second, Jar: jar}
		js := func(cl *http.Client, path, body string) (int, []byte) {
			r, err := cl.Post(base+path, "application/json", strings.NewReader(body))
			if err != nil {
				return 0, []byte(err.Error())
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, b
		}
		anon := &http.Client{Timeout: 30 * time.Second}
		if code, b := js(c, "/api/auth/setup", `{"workspaceName":"Smoke","name":"Smoke","email":"smoke@example.com","password":"`+pw+`"}`); code != http.StatusOK {
			t.Fatalf("workspace setup: %d %s\n%s", code, b, t.Logs(name))
		}
		if code, _ := js(anon, "/api/auth/setup", `{"workspaceName":"X","name":"X","email":"intruder@example.com","password":"`+pw+`"}`); code < 400 {
			t.Fatalf("a second workspace setup answered %d", code)
		}
		if code, _ := js(anon, "/api/auth/login", `{"email":"smoke@example.com","password":"wrong-password-1"}`); code < 400 {
			t.Fatalf("a wrong password answered %d", code)
		}
		jar2, _ := cookiejar.New(nil)
		user := &http.Client{Timeout: 30 * time.Second, Jar: jar2}
		if code, b := js(user, "/api/auth/login", `{"email":"smoke@example.com","password":"`+pw+`"}`); code != http.StatusOK {
			t.Fatalf("login: %d %s", code, b)
		}
		code, b := js(user, "/api/spaces", `{"page":1,"limit":10}`)
		var spaces struct {
			Data struct {
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
			} `json:"data"`
		}
		if code != http.StatusOK || json.Unmarshal(b, &spaces) != nil || len(spaces.Data.Items) == 0 {
			t.Fatalf("no default space after setup: %d %s", code, b)
		}
		code, b = js(user, "/api/pages/create", `{"title":"Smoke page","spaceId":"`+spaces.Data.Items[0].ID+`"}`)
		if code != http.StatusOK || !bytes.Contains(b, []byte(`"Smoke page"`)) {
			t.Fatalf("create page: %d %s\n%s", code, b, t.Logs(name))
		}
		if code, b := js(user, "/api/pages/recent", `{"page":1,"limit":10}`); code != http.StatusOK || !bytes.Contains(b, []byte(`"Smoke page"`)) {
			t.Fatalf("the new page is not listed: %d %.300s", code, b)
		}
		if code, _ := js(anon, "/api/pages/recent", `{"page":1,"limit":10}`); code < 400 {
			t.Fatalf("pages answered %d without a session", code)
		}
		code, html := Get(base + "/")
		if code != http.StatusOK || !strings.Contains(html, "window.CONFIG=") || !strings.Contains(html, base) {
			t.Fatalf("client not served with its runtime config: %d %.300s", code, html)
		}
		t.Logf("docmost: setup once, wrong password refused, page created and listed, client config injected: ok")
	})
}
