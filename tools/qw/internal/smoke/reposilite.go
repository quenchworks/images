package smoke

import (
	"encoding/base64"
	"strings"
	"time"
)

func init() {
	// On a read-only root with an exec /tmp (sqlite-jdbc's native library unpacks there): the UI, the
	// version from the status API, an anonymous deploy refused, a deploy with the startup token read back.
	register("reposilite", func(t *T) {
		t.User("1001")
		app := t.Name("")
		t.Start(app, []string{"--read-only", "--tmpfs", "/tmp:exec", "--tmpfs", "/app/data:uid=1001,gid=1001",
			"-p", "127.0.0.1:18090:8080"}, "-t", "smoke:Quench-Smoke-2026")
		const base = "http://127.0.0.1:18090"
		t.waitFor(90, time.Second, app, "the UI never answered", func() bool { c, _ := Get(base + "/"); return c == 200 })
		auth := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("smoke:Quench-Smoke-2026"))}
		if c, b, _ := psiDo("GET", base+"/api/status/instance", "", auth); c != 200 || (t.Want != "" && !strings.Contains(b, `"version":"`+t.Want+`"`)) {
			t.Fatalf("status: %d %s (want version %s)", c, b, t.Want)
		}
		const art = base + "/releases/com/quenchworks/smoke/1.0.0/smoke-1.0.0.jar"
		if c, _, _ := psiDo("PUT", art, "quench-smoke", nil); c != 401 && c != 403 {
			t.Fatalf("anonymous deploy was not refused: %d", c)
		}
		if c, b, _ := psiDo("PUT", art, "quench-smoke", auth); c != 200 && c != 201 {
			t.Fatalf("deploy: %d %s", c, b)
		}
		if c, b := Get(art); c != 200 || b != "quench-smoke" {
			t.Fatalf("read back: %d %q", c, b)
		}
	})
}
