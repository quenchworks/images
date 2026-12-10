package smoke

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot, /config and /downloads on volumes. The RPC whitelist is opened for the test only (the
	// image keeps upstream's 127.0.0.1 default and a Docker port mapping arrives from the bridge). Checks: the web
	// UI, the RPC session-id handshake, session-get reporting the release version, torrent-add of a paused magnet,
	// and after a restart the torrent is still there (resume files in /config persisted).
	register("transmission", func(t *T) {
		const base = "http://127.0.0.1:18213"
		cfg, dl := t.Name("config"), t.Name("dl")
		for _, v := range []string{cfg, dl} {
			t.Docker("volume", "create", v)
			v := v
			t.Cleanup(func() { docker("volume", "rm", v) })
		}
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", cfg + ":/config", "-v", dl + ":/downloads", "-p", "127.0.0.1:18213:9091"}
		args := []string{"--foreground", "--config-dir", "/config", "--download-dir", "/downloads", "--no-auth", "--allowed", "*.*.*.*"}
		start := func(name string) {
			t.Start(name, flags, args...)
			t.WaitHTTP(base+"/transmission/web/", 60, name)
		}
		name := t.Name("")
		start(name)

		if _, page := Get(base + "/transmission/web/"); !strings.Contains(strings.ToLower(page), "<!doctype html") {
			t.Fatalf("the web UI is not served:\n%.300s", page)
		}
		cl := &http.Client{Timeout: 30 * time.Second}
		sid := ""
		rpc := func(body string) (int, string) {
			for i := 0; i < 2; i++ {
				req, _ := http.NewRequest("POST", base+"/transmission/rpc", strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Transmission-Session-Id", sid)
				resp, err := cl.Do(req)
				if err != nil {
					t.Fatalf("rpc: %v", err)
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode == 409 && sid == "" {
					sid = resp.Header.Get("X-Transmission-Session-Id")
					continue
				}
				return resp.StatusCode, string(b)
			}
			return 0, ""
		}
		code, body := rpc(`{"method":"session-get"}`)
		if code != 200 || sid == "" {
			t.Fatalf("session-get (session id %q): %d %.300s", sid, code, body)
		}
		if t.Want != "" {
			t.Match(body, `"version":\s*"`+regexp.QuoteMeta(t.Want)+`[ "]`, "session version")
		}
		const hash = "0123456789abcdef0123456789abcdef01234567"
		if code, body := rpc(`{"method":"torrent-add","arguments":{"filename":"magnet:?xt=urn:btih:` + hash + `&dn=quenchworks-smoke","paused":true}}`); code != 200 || !strings.Contains(body, `"success"`) {
			t.Fatalf("torrent-add: %d %.300s", code, body)
		}
		has := func() bool {
			_, body := rpc(`{"method":"torrent-get","arguments":{"fields":["hashString","name"]}}`)
			return strings.Contains(body, hash)
		}
		if !has() {
			t.Fatalf("the added torrent is not listed")
		}

		docker("rm", "-f", name)
		sid = ""
		again := t.Name("again")
		start(again)
		if !has() {
			t.Fatalf("the torrent did not survive a restart:\n%s", t.Logs(again))
		}
		t.Logf("smoke test passed (transmission %s: read-only root, web UI, RPC handshake, version, paused magnet added and kept across a restart)", t.Want)
	})
}
