package smoke

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func init() {
	// Read-only root, nonroot, /config on a volume, as the chart runs it. Checks: /health, the API key Jackett
	// generated into ServerConfig.json answers the Torznab caps request and a wrong key is refused, the server
	// reports the release version, and after a restart the same key still works.
	register("jackett", func(t *T) {
		const base = "http://127.0.0.1:18209"
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/config", "-p", "127.0.0.1:18209:9117"}
		start := func(name string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/health", 90, name)
		}
		name := t.Name("")
		start(name)

		var cfg struct{ APIKey string }
		dir, err := os.MkdirTemp("", "jackett-smoke")
		if err != nil {
			t.Fatalf("temp dir: %v", err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		t.waitFor(20, 1e9, name, "no API key in /config/ServerConfig.json", func() bool {
			f := filepath.Join(dir, "ServerConfig.json")
			if _, err := docker("cp", name+":/config/ServerConfig.json", f); err != nil {
				return false
			}
			b, _ := os.ReadFile(f)
			return json.Unmarshal(b, &cfg) == nil && len(cfg.APIKey) >= 32
		})
		caps := func(k string) string {
			_, body := Get(base + "/api/v2.0/indexers/all/results/torznab/api?t=caps&apikey=" + k)
			return body
		}
		t.Contains(caps(cfg.APIKey), "<caps>", "Torznab caps with the generated key")
		if b := caps("wrong-key"); strings.Contains(b, "<caps>") {
			t.Fatalf("a wrong API key was accepted:\n%.300s", b)
		}
		if t.Want != "" {
			t.Contains(t.Logs(name), "Starting Jackett v"+t.Want, "the version in the startup log")
		}

		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		t.Contains(caps(cfg.APIKey), "<caps>", "Torznab caps with the same key after a restart")
		t.Logf("smoke test passed (jackett %s: read-only root on /config, /health, API key generated, checked and kept across a restart)", t.Want)
	})
}
