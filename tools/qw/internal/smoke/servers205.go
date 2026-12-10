package smoke

import (
	"strings"
)

func init() {
	// Against the catalog's Transmission image as the torrent client, on a read-only root with /config on a volume:
	// the daemon writes its template config.js, validates the client over RPC at startup ("Your configuration is
	// valid!"), /api/ping answers without a key, /api/status refuses no key and a wrong one and accepts the right one,
	// and the CLI reports the release version.
	register("cross-seed", func(t *T) {
		const base = "http://127.0.0.1:18216"
		key := strings.Repeat("0123456789ab", 4)
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		tr := t.Name("tr")
		t.Docker("run", "-d", "--name", tr, "--network", net, "ghcr.io/quenchworks/images/transmission:4.1.5",
			"--foreground", "--config-dir", "/tmp", "--download-dir", "/tmp", "--allowed", "*.*.*.*")
		t.Cleanup(func() { docker("rm", "-f", tr) })
		ip := strings.TrimSpace(t.Docker("inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", tr))
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		name := t.Name("")
		t.Start(name, []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/config",
			"-p", "127.0.0.1:18216:2468"},
			"daemon", "--torrent-clients", "transmission:http://"+ip+":9091/transmission/rpc", "--api-key", key,
			// the template's flexible matching and season packs need linkDirs; without linking upstream says strict
			"--match-mode", "strict", "--no-season-from-episodes")
		t.WaitHTTP(base+"/api/ping", 180, name)
		t.waitFor(120, 2e9, name, "no \"Your configuration is valid!\" (the Transmission client check)", func() bool {
			return strings.Contains(t.Logs(name), "Your configuration is valid!")
		})
		get := func(h map[string]string) int { c, _ := DoH("GET", base+"/api/status", "", h); return c }
		if c := get(nil); c != 401 {
			t.Fatalf("status without the key: %d, want 401", c)
		}
		if c := get(map[string]string{"X-Api-Key": strings.Repeat("f", 48)}); c != 401 {
			t.Fatalf("status with a wrong key: %d, want 401", c)
		}
		if c := get(map[string]string{"X-Api-Key": key}); c != 200 {
			t.Fatalf("status with the key: %d\n%s", c, t.Logs(name))
		}
		if out := t.Docker("exec", name, "node", "-p", `require("fs").readdirSync("/config").join(" ")`); !strings.Contains(out, "config.js") || !strings.Contains(out, "cross-seed.db") {
			t.Fatalf("/config after start: %q, want config.js and cross-seed.db", out)
		}
		out := t.Docker("exec", name, "node", "/app/dist/cmd.js", "--version")
		if t.Want != "" && !strings.Contains(out, t.Want) {
			t.Fatalf("cross-seed --version: %q, want %s", out, t.Want)
		}
		t.Logf("smoke test passed (cross-seed %s: read-only root, Transmission client validated, API key required, config and database on the volume)", t.Want)
	})
}
