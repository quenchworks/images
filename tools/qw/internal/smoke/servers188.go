package smoke

import (
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot, data on a named volume, no Docker socket: the bundled backend boots on plain node,
	// serves the frontend and the socket.io handshake, creates its database, and comes back on the same volume.
	// The compose plugin and the version are checked by running the image's own binaries.
	register("dockge", func(t *T) {
		const base = "http://127.0.0.1:18192"
		u := t.User("1001")
		t.WantVersion(t.RunEntry("/usr/bin/node", "-p", "require('/app/package.json').version"))
		t.Contains(t.RunEntry("/usr/bin/docker", "compose", "version"), "Docker Compose version", "compose plugin")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		start := func(name string) {
			t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/app/data", "-p", "127.0.0.1:18192:5001"})
			t.waitFor(90, time.Second, name, "the server never served the frontend", func() bool {
				if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
					t.Fatalf("dockge exited\n%s", t.Logs(name))
				}
				c, body := Get(base + "/")
				return c == 200 && strings.Contains(body, "<title>Dockge</title>")
			})
			if c, body := Get(base + "/socket.io/?EIO=4&transport=polling"); c != 200 || !strings.Contains(body, `"sid"`) {
				t.Fatalf("socket.io handshake: %d %.300s\n%s", c, body, t.Logs(name))
			}
		}
		first := t.Name("1")
		start(first)
		t.WaitLog(first, "Listening on", 30)
		t.Docker("rm", "-f", first)
		second := t.Name("2")
		start(second)
		if logs := t.Logs(second); strings.Contains(logs, "Database migration failed") {
			t.Fatalf("migrations failed on restart\n%s", logs)
		}
		t.Logf("smoke test passed (dockge %s: compose plugin, read-only boot on plain node, frontend, socket.io, restart on the same volume; user %s)", t.Want, u)
	})
}
