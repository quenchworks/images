package smoke

import (
	"os"
	"path/filepath"
	"strings"
)

func init() {
	// Read-only root, nonroot: nginx serves the Ember build on :4200 (deep links fall back to
	// index.html), answers {} for the runtime config when none is mounted, and serves a mounted one.
	register("fleetbase-console", func(t *T) {
		u := t.User("1001")
		bare := t.Name("bare")
		t.Start(bare, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-p", "127.0.0.1:18182:4200"})
		idx := t.WaitHTTP("http://127.0.0.1:18182/", 60, bare)
		t.Contains(idx, "<script", "index.html")
		deep := t.WaitHTTP("http://127.0.0.1:18182/fleet-ops/operations/orders", 10, bare)
		if deep != idx {
			t.Fatalf("a deep link did not fall back to index.html")
		}
		if cfg := strings.TrimSpace(t.WaitHTTP("http://127.0.0.1:18182/fleetbase.config.json", 10, bare)); cfg != "{}" {
			t.Fatalf("runtime config without a mount: %q, want {}", cfg)
		}
		dir := t.TempDir()
		f := filepath.Join(dir, "fleetbase.config.json")
		if err := os.WriteFile(f, []byte(`{"API_HOST":"https://api.smoke.example"}`), 0o644); err != nil {
			t.Fatalf("%v", err)
		}
		cfgd := t.Name("cfg")
		t.Start(cfgd, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-p", "127.0.0.1:18183:4200",
			"-v", f + ":/opt/fleetbase-console/fleetbase.config.json:ro"})
		t.Contains(t.WaitHTTP("http://127.0.0.1:18183/fleetbase.config.json", 60, cfgd), "api.smoke.example", "mounted runtime config")
		t.Logf("console, SPA fallback and runtime config ok as uid %s", u)
	})
}
