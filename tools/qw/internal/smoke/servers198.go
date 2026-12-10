package smoke

import (
	"regexp"
	"strings"
)

func init() {
	// Read-only root, nonroot, /config on a volume, the API key from PROWLARR__AUTH__APIKEY, as the chart runs it.
	// Checks: /ping, the release version from the API, the key is required and a wrong one is refused, the web UI
	// is served, and a tag written through the API is still there after a restart (SQLite on the volume).
	register("prowlarr", func(t *T) {
		const base = "http://127.0.0.1:18208"
		const key = "0123456789abcdef0123456789abcdef"
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/config",
			"-e", "PROWLARR__AUTH__APIKEY=" + key, "-p", "127.0.0.1:18208:9696"}
		start := func(name string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/ping", 90, name)
		}
		name := t.Name("")
		start(name)

		api := func(method, path, k, body string) (int, string) {
			return DoH(method, base+"/api/v1"+path, body, map[string]string{"X-Api-Key": k, "Content-Type": "application/json"})
		}
		code, st := api("GET", "/system/status", key, "")
		if code != 200 {
			t.Fatalf("system/status with the key: %d %.300s\n%s", code, st, t.Logs(name))
		}
		if t.Want != "" {
			t.Match(st, `"version":\s*"`+regexp.QuoteMeta(t.Want)+`"`, "system/status version")
		}
		for _, k := range []string{"", "wrong-key"} {
			if c, _ := api("GET", "/system/status", k, ""); c != 401 {
				t.Fatalf("system/status with key %q answered %d, expected 401", k, c)
			}
		}
		if _, page := Get(base + "/"); !strings.Contains(page, "<html") {
			t.Fatalf("the web UI is not served:\n%.300s", page)
		}
		if c, b := api("POST", "/tag", key, `{"label":"quenchsmoke"}`); c != 201 {
			t.Fatalf("creating a tag: %d %.300s", c, b)
		}

		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		_, tags := api("GET", "/tag", key, "")
		t.Contains(tags, "quenchsmoke", "the tag after a restart")
		t.Logf("smoke test passed (prowlarr %s: read-only root on /config, /ping, API key required and checked, web UI, data kept across a restart)", t.Want)
	})
}
