package smoke

import (
	"bytes"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"
)

func init() {
	register("tubearchivist", func(t *T) {
		const b = "http://127.0.0.1:18000"
		u := t.User("1001")
		out := t.RunEntry("/bin/bash", "-c", "ffmpeg -hide_banner -version; AtomicParsley --version; "+
			`python -c "import yt_dlp; i = yt_dlp.YoutubeDL({'js_runtimes': {'bun': {}}})._js_runtimes['bun'].info; print('js runtime', i.name, i.version, i.supported)"`)
		for _, w := range []string{"ffmpeg version", "AtomicParsley version", "js runtime bun "} {
			t.Contains(out, w, "bundled tool")
		}
		// yt-dlp only uses a runtime it judges new enough for its challenge solver
		t.Contains(out, " True", "yt-dlp accepts bun")
		net_, es, kv, name := t.Name("net"), t.Name("es"), t.Name("kv"), t.Name("")
		t.Docker("network", "create", net_)
		t.Cleanup(func() { docker("network", "rm", net_) })
		t.Cleanup(func() { docker("rm", "-f", es, kv) })
		// TubeArchivist refuses to start unless Elasticsearch 8 or 9 has path.repo set (its snapshot backups)
		t.Docker("run", "-d", "--name", es, "--network", net_, "--network-alias", "es", "-e", "ES_JAVA_OPTS=-Xms512m -Xmx512m",
			"-e", "ES_CONFIG_EXTRA=path.repo: /tmp/snapshot", envOr("ELASTICSEARCH_IMAGE", "ghcr.io/quenchworks/images/elasticsearch:9.6.0"))
		t.Docker("run", "-d", "--name", kv, "--network", net_, "--network-alias", "kv", envOr("VALKEY_IMAGE", "ghcr.io/quenchworks/images/valkey:9.1.3"), "--requirepass", "kvpw")
		const pass = "quench-smoke-pw"
		t.Start(name, []string{"--network", net_, "--read-only", "-p", "127.0.0.1:18000:8000",
			"--tmpfs", "/cache:rw,uid=1001,gid=1001", "--tmpfs", "/youtube:rw,uid=1001,gid=1001", "--tmpfs", "/tmp:rw,mode=1777",
			"-e", "TA_HOST=127.0.0.1 localhost", "-e", "TA_USERNAME=admin", "-e", "TA_PASSWORD=" + pass,
			"-e", "ELASTIC_PASSWORD=unused", "-e", "ES_URL=http://es:9200", "-e", "ES_SNAPSHOT_DIR=/tmp/snapshot", "-e", "REDIS_CON=redis://:kvpw@kv:6379", "-e", "TZ=UTC"})
		t.waitFor(150, 2*time.Second, name, "the web server never answered /api/ping/", func() bool {
			if s := t.Docker("inspect", "-f", "{{.State.Status}}", name); s != "running" {
				t.Fatalf("container died during startup\n%s", t.Logs(name))
			}
			code, _ := Get(b + "/api/ping/")
			return code == http.StatusUnauthorized || code == http.StatusForbidden
		})
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar, Timeout: 15 * time.Second}
		login := func(pw string) int {
			r, err := c.Post(b+"/api/user/login/", "application/json", bytes.NewBufferString(`{"username":"admin","password":"`+pw+`"}`))
			if err != nil {
				t.Fatalf("login: %v", err)
			}
			r.Body.Close()
			return r.StatusCode
		}
		if code := login("wrong"); code != http.StatusBadRequest {
			t.Fatalf("login with a wrong password answered %d, want 400", code)
		}
		if code := login(pass); code != http.StatusNoContent {
			t.Fatalf("login answered %d, want 204\n%s", code, t.Logs(name))
		}
		r, err := c.Get(b + "/api/ping/")
		if err != nil {
			t.Fatalf("ping: %v", err)
		}
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		ping := string(body)
		t.Contains(ping, `"response":"pong"`, "authenticated ping")
		if t.Want != "" {
			t.Contains(ping, t.Want, "version")
		}
		// the startup created the Elasticsearch indexes, so a stats read goes through to them
		r, err = c.Get(b + "/api/stats/video/")
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatalf("stats read from Elasticsearch: %v %v\n%s", err, r, t.Logs(name))
		}
		r.Body.Close()
		_, home := Get(b + "/")
		if !strings.Contains(home, `<div id="root"`) && !strings.Contains(home, "TubeArchivist") {
			t.Fatalf("web UI index missing:\n%.400s", home)
		}
		t.Logf("smoke test passed (%s; login, ping, Elasticsearch stats, web UI, read-only rootfs, uid %s)", strings.TrimSpace(ping), u)
	})
}
