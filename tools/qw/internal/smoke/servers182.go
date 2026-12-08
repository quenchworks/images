package smoke

import (
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs with the Docker socket: Arcane migrates its SQLite database in /app/data,
	// seeds the admin from ARCANE_DEFAULT_ADMIN_PASSWORD, /api/health/ready reports both the database and
	// the Docker daemon reachable as uid 1001 through the socket's group, the right password logs in and
	// a wrong one is refused.
	register("arcane", func(t *T) {
		const base = "http://127.0.0.1:18183"
		const sock = "/var/run/docker.sock"
		const pw = "Smoke-Arcane-2026-pass"
		u := t.User("1001")
		t.Contains(t.RunAny("version"), t.Want, "arcane version")
		bb := envOr("BUSYBOX_IMAGE", "ghcr.io/quenchworks/images/busybox@sha256:041302c8da3a2e182ecc2eac3c56c4f47a13c03cc284d255489c0be741893b64")
		t.Docker("pull", "-q", bb) // so the output below is only stat's
		out := strings.Fields(t.Docker("run", "--rm", "--user", "0", "--entrypoint", "stat", "-v", sock+":"+sock, bb, "-c", "%g", sock))
		gid := out[len(out)-1]
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--tmpfs", "/app/data:rw,uid=1001,gid=1001",
			"-v", sock + ":" + sock, "--group-add", gid, "-p", "127.0.0.1:18183:3552",
			"-e", "ARCANE_ENCRYPTION_KEY=smoke-arcane-encryption-key-0123456789",
			"-e", "ARCANE_DEFAULT_ADMIN_PASSWORD=" + pw})
		t.waitFor(90, time.Second, name, "arcane never reported ready", func() bool {
			if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
				t.Fatalf("arcane exited\n%s", t.Logs(name))
			}
			c, _ := Get(base + "/api/health/ready")
			return c == 200
		})
		if c, body := Get(base + "/"); c != 200 || !strings.Contains(body, "_app/") {
			t.Fatalf("index: %d %.300s", c, body)
		}
		if c, body := Post(base+"/api/auth/login", "application/json", `{"username":"arcane","password":"`+pw+`"}`); c != 200 || !strings.Contains(body, "token") {
			t.Fatalf("admin login: %d %.300s", c, body)
		}
		if c, _ := Post(base+"/api/auth/login", "application/json", `{"username":"arcane","password":"wrong-password-123"}`); c != 401 {
			t.Fatalf("wrong password answered %d, want 401", c)
		}
		t.Logf("smoke test passed (arcane %s: read-only boot, database and Docker ready as uid 1001 via group %s, UI index, admin login, wrong password 401; user %s)", t.Want, gid, u)
	})
}
