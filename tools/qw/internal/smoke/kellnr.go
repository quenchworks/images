package smoke

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"time"
)

func init() {
	// On a read-only root with an admin token from KELLNR_SETUP__ADMIN_TOKEN: health, the sparse index
	// config, an anonymous publish refused, a publish with the token (cargo's wire format) listed in the
	// sparse index and downloaded back.
	register("kellnr", func(t *T) {
		t.User("1001")
		if v := strings.TrimSpace(t.RunAny("--version")); t.Want != "" && !strings.HasSuffix(v, " "+t.Want) {
			t.Fatalf("kellnr --version = %q, want %s", v, t.Want)
		}
		const token = "QuenchSmokeToken2026xxxxxxxxxxxx"
		app := t.Name("")
		t.Start(app, []string{"--read-only", "--tmpfs", "/tmp", "--tmpfs", "/var/lib/kellnr:uid=1001,gid=1001",
			"-e", "KELLNR_SETUP__ADMIN_TOKEN=" + token, "-e", "KELLNR_SETUP__ADMIN_PWD=Quench-Smoke-2026",
			"-e", "KELLNR_ORIGIN__HOSTNAME=127.0.0.1", "-e", "KELLNR_ORIGIN__PORT=18100",
			"-p", "127.0.0.1:18100:8000"}, "start")
		const base = "http://127.0.0.1:18100"
		t.waitFor(90, time.Second, app, "/api/v1/health never answered", func() bool { c, _ := Get(base + "/api/v1/health"); return c == 200 })
		c, b := Get(base + "/api/v1/crates/config.json")
		var cfg struct{ DL string }
		if c != 200 || json.Unmarshal([]byte(b), &cfg) != nil || cfg.DL == "" {
			t.Fatalf("config.json: %d %s", c, b)
		}
		meta, _ := json.Marshal(map[string]any{"name": "qwsmoke", "vers": "1.0.0", "deps": []any{}, "features": map[string]any{}, "license": "MIT"})
		crate := []byte{0x1f, 0x8b, 0x08, 0x00}
		var body []byte
		body = binary.LittleEndian.AppendUint32(body, uint32(len(meta)))
		body = append(body, meta...)
		body = binary.LittleEndian.AppendUint32(body, uint32(len(crate)))
		body = append(body, crate...)
		if c, _, _ := psiDo("PUT", base+"/api/v1/crates/new", string(body), nil); c != 401 && c != 403 {
			t.Fatalf("anonymous publish was not refused: %d", c)
		}
		if c, b, _ := psiDo("PUT", base+"/api/v1/crates/new", string(body), map[string]string{"Authorization": token}); c != 200 {
			t.Fatalf("publish: %d %s", c, b)
		}
		if c, b := Get(base + "/api/v1/crates/qw/sm/qwsmoke"); c != 200 || !strings.Contains(b, `"vers":"1.0.0"`) {
			t.Fatalf("sparse index: %d %s", c, b)
		}
		dl := strings.NewReplacer("{crate}", "qwsmoke", "{version}", "1.0.0").Replace(cfg.DL)
		if !strings.Contains(cfg.DL, "{crate}") {
			dl = strings.TrimSuffix(cfg.DL, "/") + "/qwsmoke/1.0.0/download"
		}
		if c, b := Get(dl); c != 200 || b != string(crate) {
			t.Fatalf("download %s: %d %d bytes", dl, c, len(b))
		}
	})
}
