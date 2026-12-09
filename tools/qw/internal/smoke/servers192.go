package smoke

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot, data on a volume: an admin with a known API key is seeded into data/users (Jotty has
	// no environment-made first user), then the API refuses a request without the key, creates a checklist with it
	// (written under data/ through the symlink), lists it back, serves the login page, and still lists it after a
	// restart on the same volume. git --version proves the history backend's binary is in the image.
	register("jotty", func(t *T) {
		const base = "http://127.0.0.1:18201"
		const key = "ck_quench_smoke_0123456789abcdef0123456789abcdef"
		u := t.User("1001")
		t.Contains(t.RunEntry("git", "--version"), "git version", "git in the image")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		sum := sha256.Sum256([]byte("Quench-Smoke-1"))
		users := `[{"username":"quench","passwordHash":"` + hex.EncodeToString(sum[:]) + `","isAdmin":true,"isSuperAdmin":true,"apiKey":"` + key + `"}]`
		t.Docker("run", "--rm", "-v", vol+":/var/lib/jotty", "--entrypoint", "/bin/sh", t.Image, "-c",
			`mkdir -p /var/lib/jotty/data/users && printf '%s' "$0" > /var/lib/jotty/data/users/users.json`, users)
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/var/lib/jotty", "-p", "127.0.0.1:18201:3000"}
		hdr := map[string]string{"x-api-key": key, "Content-Type": "application/json"}
		start := func(name string) {
			t.Start(name, flags)
			for i := 0; i < 90; i++ {
				if c, body := Get(base + "/api/health"); c == http.StatusOK && strings.Contains(body, `"status":"healthy"`) {
					t.Contains(body, t.Want, "the version /api/health reports")
					return
				}
				time.Sleep(2 * time.Second)
			}
			t.Fatalf("jotty did not report healthy:\n%s", t.Logs(name))
		}
		name := t.Name("")
		start(name)
		if c, _ := DoH("GET", base+"/api/checklists", "", nil); c != http.StatusUnauthorized {
			t.Fatalf("the API answered %d without a key, want 401", c)
		}
		c, body := DoH("POST", base+"/api/checklists", `{"title":"quench smoke list","category":"Uncategorized"}`, hdr)
		if c != http.StatusOK {
			t.Fatalf("creating a checklist: %d %s\n%s", c, body, t.Logs(name))
		}
		_, body = DoH("GET", base+"/api/checklists", "", hdr)
		t.Contains(body, "quench smoke list", "the checklist listed back")
		c, body = Get(base + "/auth/login")
		if c != http.StatusOK {
			t.Fatalf("the login page answered %d", c)
		}
		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		_, body = DoH("GET", base+"/api/checklists", "", hdr)
		t.Contains(body, "quench smoke list", "the checklist after a restart")
		t.Logf("smoke test passed (jotty %s: read-only boot, health and version, API key refused when missing, checklist created on the volume and kept across a restart, login page served, git present; user %s)", t.Want, u)
	})
}
