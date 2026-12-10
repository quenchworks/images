package smoke

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func init() {
	// Read-only root, nonroot, /config on a volume, as the chart runs it. Checks: the web UI, the API key Bazarr
	// generated into config.yaml answers /api/system/status with the release version and a wrong key is refused,
	// and after a restart the same key still works (config and database persisted).
	register("bazarr", func(t *T) {
		const base = "http://127.0.0.1:18210"
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/config", "-p", "127.0.0.1:18210:6767"}
		start := func(name string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/", 120, name)
		}
		name := t.Name("")
		start(name)

		dir, err := os.MkdirTemp("", "bazarr-smoke")
		if err != nil {
			t.Fatalf("temp dir: %v", err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		re := regexp.MustCompile(`(?m)^auth:\n(?:  .*\n)*?  apikey: '?([0-9a-f]{32})'?$`)
		var key string
		t.waitFor(30, 1e9, name, "no auth.apikey in /config/config/config.yaml", func() bool {
			f := filepath.Join(dir, "config.yaml")
			if _, err := docker("cp", name+":/config/config/config.yaml", f); err != nil {
				return false
			}
			b, _ := os.ReadFile(f)
			if m := re.FindSubmatch(b); m != nil {
				key = string(m[1])
			}
			return key != ""
		})
		status := func(k string) (int, string) {
			return DoH("GET", base+"/api/system/status", "", map[string]string{"X-API-KEY": k})
		}
		code, st := status(key)
		if code != 200 {
			t.Fatalf("system/status with the key: %d %.300s\n%s", code, st, t.Logs(name))
		}
		if t.Want != "" {
			t.Match(st, `"bazarr_version":\s*"v?`+regexp.QuoteMeta(t.Want)+`"`, "system/status version")
		}
		if c, _ := status("0123456789abcdef0123456789abcdef"); c == 200 {
			t.Fatalf("a wrong API key was accepted")
		}
		if _, page := Get(base + "/"); !strings.Contains(page, "<html") && !strings.Contains(page, "<!doctype html") {
			t.Fatalf("the web UI is not served:\n%.300s", page)
		}

		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		if c, _ := status(key); c != 200 {
			t.Fatalf("the API key changed across a restart: %d", c)
		}
		t.Logf("smoke test passed (bazarr %s: read-only root on /config, web UI, API key generated, checked and kept across a restart)", t.Want)
	})
}
