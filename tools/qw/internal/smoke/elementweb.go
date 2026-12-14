package smoke

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func init() {
	// Element Web: nginx serves the client on a read-only rootfs, a mounted config.json replaces the default,
	// /version names the release, and the security headers come back on every path.
	register("element-web", func(t *T) {
		dir, err := os.MkdirTemp("", "element-web-smoke")
		if err != nil {
			t.Fatalf("temp dir: %v", err)
		}
		defer os.RemoveAll(dir)
		cfg := `{"default_server_config":{"m.homeserver":{"base_url":"https://matrix.example.org"}},"brand":"QuenchSmoke"}`
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		os.Chmod(dir, 0o755)

		base := "http://127.0.0.1:18133"
		_, body := t.httpUp([]string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", dir + "/config.json:/etc/element-web/config.json:ro", "-p", "127.0.0.1:18133:8080"}, base+"/", 30)
		t.ContainsFold(body, "element", "served page")

		if t.Want != "" {
			if _, v := Get(base + "/version"); strings.TrimSpace(v) != t.Want {
				t.Fatalf("/version: want %s, got %q", t.Want, v)
			}
		}

		code, c := Get(base + "/config.json")
		var got struct {
			Brand string `json:"brand"`
		}
		if code != 200 || json.Unmarshal([]byte(c), &got) != nil || got.Brand != "QuenchSmoke" {
			t.Fatalf("/config.json did not serve the mounted config (HTTP %d): %.200s", code, c)
		}
		// config.<hostname>.json is optional; the client falls back to config.json on a 404
		if code, _ := Get(base + "/config.127.0.0.1.json"); code != 404 {
			t.Fatalf("/config.<host>.json: want 404, got %d", code)
		}

		for _, p := range []string{"/", "/config.json", "/version"} {
			r, err := httpc.Get(base + p)
			if err != nil {
				t.Fatalf("%s: %v", p, err)
			}
			r.Body.Close()
			if r.Header.Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(r.Header.Get("Content-Security-Policy"), "frame-ancestors") {
				t.Fatalf("%s: security headers missing: %v", p, r.Header)
			}
		}
		t.Logf("element-web: client served read-only, mounted config.json served, version and headers ok (nonroot user: %s)", t.User("1001"))
	})
}
