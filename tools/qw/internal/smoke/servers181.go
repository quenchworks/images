package smoke

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

func init() {
	// Against our PostgreSQL and Valkey, read-only root, nonroot: init_database migrates in a one-shot
	// container, bootstrap_dev (DEBUG on, that container only) makes a user, org, project, key and API token,
	// the web container serves health and the Angular index, a Sentry-format event sent to the store endpoint
	// with the project key becomes an issue the API lists (ingest runs on the in-process task worker).
	register("glitchtip", func(t *T) {
		const base = "http://127.0.0.1:18182"
		const pw = "Smoke-GlitchTip-2026"
		u := t.User("1001")
		net, db, kv := t.Name("net"), t.Name("db"), t.Name("kv")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db",
			"-e", "POSTGRES_PASSWORD="+pw, "-e", "POSTGRES_DB=glitchtip", envOr("POSTGRES_IMAGE", "ghcr.io/quenchworks/images/postgresql:18.6"))
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Docker("run", "-d", "--name", kv, "--network", net, "--network-alias", "kv",
			envOr("VALKEY_IMAGE", "ghcr.io/quenchworks/images/valkey:9.1.4"), "--requirepass", pw)
		t.Cleanup(func() { docker("rm", "-f", kv) })
		t.waitFor(60, 2*time.Second, db, "postgres never answered", func() bool {
			_, err := docker("exec", db, "pg_isready", "-h", "127.0.0.1", "-U", "postgres")
			return err == nil
		})
		vol := t.Name("uploads")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		flags := []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/code/uploads",
			"-e", "SECRET_KEY=smoke-glitchtip-secret-key-0123456789abcdef", "-e", "GLITCHTIP_DOMAIN=" + base,
			"-e", "DATABASE_URL=postgres://postgres:" + pw + "@db:5432/glitchtip", "-e", "VALKEY_URL=redis://:" + pw + "@kv:6379/0"}
		if out, err := t.RunFlags(flags, "python", "manage.py", "init_database"); err != nil {
			t.Fatalf("init_database: %v\n%s", err, out)
		}
		boot, err := t.RunFlags(append(flags, "-e", "DEBUG=True"), "python", "manage.py", "bootstrap_dev")
		if err != nil {
			t.Fatalf("bootstrap_dev: %v\n%s", err, boot)
		}
		tok := regexp.MustCompile(`Token:\s+(\S+)`).FindStringSubmatch(boot)
		dsn := regexp.MustCompile(`DSN:\s+https?://([0-9a-f]+)@[^/]+/(\d+)`).FindStringSubmatch(boot)
		if tok == nil || dsn == nil {
			t.Fatalf("bootstrap_dev printed no token or DSN:\n%s", boot)
		}
		name := t.Name("web")
		t.Start(name, append(flags, "-e", "SKIP_INIT=true", "-p", "127.0.0.1:18182:8000"))
		t.WaitHTTP(base+"/_health/", 90, name)
		_, idx := Get(base + "/")
		t.Contains(idx, "<gt-root", "frontend index")
		cl := &http.Client{Timeout: 30 * time.Second, Transport: noKeepAlive()}
		ev := `{"event_id":"5f3c0e1a9b8d4c7e8a6b2d1f0e9c8b7a","platform":"python","level":"error",` +
			`"exception":{"values":[{"type":"QuenchSmokeError","value":"smoke event"}]}}`
		req, _ := http.NewRequest("POST", base+"/api/"+dsn[2]+"/store/", strings.NewReader(ev))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_key="+dsn[1]+", sentry_client=quench-smoke/1.0")
		r, err := cl.Do(req)
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Fatalf("store: HTTP %d %s\n%s", r.StatusCode, b, t.Logs(name))
		}
		t.waitFor(45, 2*time.Second, name, "the event never became an issue", func() bool {
			q, _ := http.NewRequest("GET", base+"/api/0/projects/org/project/issues/", nil)
			q.Header.Set("Authorization", "Bearer "+tok[1])
			r, err := cl.Do(q)
			if err != nil {
				return false
			}
			defer r.Body.Close()
			var issues []map[string]any
			body, _ := io.ReadAll(r.Body)
			return r.StatusCode == 200 && json.Unmarshal(body, &issues) == nil && len(issues) > 0 &&
				strings.Contains(string(body), "QuenchSmokeError")
		})
		t.Logf("migrations, health, frontend index and event ingest to an issue ok as uid %s", u)
	})
}
