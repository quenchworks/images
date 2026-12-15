package smoke

import (
	"strings"
	"time"
)

func init() {
	// No config.json: Stalwart starts in bootstrap mode, a setup wizard on 8080. The admin UI it serves is
	// unpacked from the zip baked into the image (file:// default), so it loads without reaching GitHub.
	register("stalwart", func(t *T) {
		const base = "http://127.0.0.1:18216"
		etc, data := t.Name("etc"), t.Name("data")
		for _, v := range []string{etc, data} {
			t.Docker("volume", "create", v)
		}
		t.Cleanup(func() { docker("volume", "rm", etc, data) })
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", etc + ":/etc/stalwart",
			"-v", data + ":/var/lib/stalwart", "-e", "STALWART_RECOVERY_ADMIN=admin:smoke-pass", "-p", "127.0.0.1:18216:8080"})
		t.WaitHTTP(base+"/healthz/live", 90, name)
		t.Contains(t.Logs(name), "bootstrap", "bootstrap mode in the log")
		t.waitFor(30, 2*time.Second, name, "the baked web UI is not served at /admin", func() bool {
			c, b := Get(base + "/admin")
			return c == 200 && strings.Contains(strings.ToLower(b), "<html")
		})
	})
}
