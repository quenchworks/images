package smoke

import (
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot, data on a named volume: the app runs its migrations into SQLite, reports the image's
	// version, serves the web client, stores a vendor through the API, and still has it after a restart on the same volume.
	register("spoolman", func(t *T) {
		const base = "http://127.0.0.1:18193"
		u := t.User("1001")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		start := func(name string) {
			t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/data", "-p", "127.0.0.1:18193:8000"})
			t.waitFor(90, time.Second, name, "the API never answered", func() bool {
				if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
					t.Fatalf("spoolman exited\n%s", t.Logs(name))
				}
				c, _ := Get(base + "/api/v1/health")
				return c == 200
			})
		}
		first := t.Name("1")
		start(first)
		_, info := Get(base + "/api/v1/info")
		t.Contains(info, `"version":"`+t.Want+`"`, "API version")
		if c, body := Get(base + "/"); c != 200 || !strings.Contains(body, "<title>Spoolman</title>") {
			t.Fatalf("web client: %d %.300s", c, body)
		}
		if c, body := Post(base+"/api/v1/vendor", "application/json", `{"name":"QuenchSmoke"}`); c != 200 {
			t.Fatalf("create vendor: %d %.300s\n%s", c, body, t.Logs(first))
		}
		t.Docker("rm", "-f", first)
		second := t.Name("2")
		start(second)
		_, vendors := Get(base + "/api/v1/vendor")
		t.Contains(vendors, `"name":"QuenchSmoke"`, "vendor kept across restart")
		t.Logf("smoke test passed (spoolman %s: read-only boot, migrations, API version, web client, vendor kept across restart; user %s)", t.Want, u)
	})
}
