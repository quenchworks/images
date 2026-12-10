package smoke

import (
	"strings"
)

func init() {
	// Read-only root, nonroot, /config on a volume. Checks: the server reaches /readyz on the management port, the
	// API refuses a request without the key and with a wrong one, accepts RECYCLARR_API_KEY as a Bearer token, the
	// config templates list is filled (the server cloned the template repository with git), and the recyclarr CLI
	// in the image reports the release version.
	register("recyclarr", func(t *T) {
		const api, mgmt = "http://127.0.0.1:18214", "http://127.0.0.1:18215"
		key := strings.Repeat("smoke-key-", 4)
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/config",
			"-p", "127.0.0.1:18214:7982", "-p", "127.0.0.1:18215:7983", "-e", "RECYCLARR_API_KEY=" + key})
		t.WaitHTTP(mgmt+"/readyz", 120, name)

		get := func(path, auth string) (int, string) {
			h := map[string]string{}
			if auth != "" {
				h["Authorization"] = "Bearer " + auth
			}
			return DoH("GET", api+path, "", h)
		}
		if c, _ := get("/api/v1/diagnostics", ""); c != 401 {
			t.Fatalf("diagnostics without the key: %d, want 401", c)
		}
		if c, _ := get("/api/v1/diagnostics", strings.Repeat("wrong-key-", 4)); c != 401 {
			t.Fatalf("diagnostics with a wrong key: %d, want 401", c)
		}
		if c, b := get("/api/v1/diagnostics", key); c != 200 {
			t.Fatalf("diagnostics with the key: %d %.300s\n%s", c, b, t.Logs(name))
		}
		t.waitFor(180, 2e9, name, "the config templates list stayed empty (git clone of the template repository)", func() bool {
			c, b := get("/api/v1/config-templates", key)
			return c == 200 && strings.Contains(b, "sonarr") && strings.Contains(b, "radarr")
		})
		out := t.Docker("exec", name, "recyclarr", "--version")
		if t.Want != "" && !strings.Contains(out, t.Want) {
			t.Fatalf("recyclarr --version: %q, want %s", out, t.Want)
		}
		t.Logf("smoke test passed (recyclarr %s: read-only root, readyz, API key required, templates cloned with git, CLI version)", t.Want)
	})
}
