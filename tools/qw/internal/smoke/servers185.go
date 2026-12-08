package smoke

import (
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot, notes on a tmpfs at /app/.data: the server answers its ping, serves the client,
	// stores an (already encrypted, here opaque) note and hands it back once, then forgets a burn-after-reading note.
	register("enclosed", func(t *T) {
		const base = "http://127.0.0.1:18187"
		u := t.User("1001")
		t.LabelVersion()
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/app/.data:rw,uid=1001,gid=1001", "-p", "127.0.0.1:18187:8787"})
		t.waitFor(60, time.Second, name, "the server never answered /api/ping", func() bool {
			if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
				t.Fatalf("enclosed exited\n%s", t.Logs(name))
			}
			c, body := Get(base + "/api/ping")
			return c == 200 && strings.Contains(body, `"ok"`)
		})
		if c, body := Get(base + "/"); c != 200 || !strings.Contains(body, "<html") {
			t.Fatalf("index: %d %.300s", c, body)
		}
		const payload = "c21va2UtZW5jbG9zZWQtcGF5bG9hZA"
		note := `{"payload":"` + payload + `","deleteAfterReading":true,"ttlInSeconds":3600,"encryptionAlgorithm":"aes-256-gcm","serializationFormat":"cbor-array"}`
		c, body := Post(base+"/api/notes", "application/json", note)
		i := strings.Index(body, `"noteId":"`)
		if c != 200 || i < 0 {
			t.Fatalf("create note: %d %.300s", c, body)
		}
		id := body[i+len(`"noteId":"`):]
		id = id[:strings.Index(id, `"`)]
		if c, body := Get(base + "/api/notes/" + id); c != 200 || !strings.Contains(body, payload) {
			t.Fatalf("read note: %d %.300s", c, body)
		}
		if c, body := Get(base + "/api/notes/" + id); c != 404 {
			t.Fatalf("a burn-after-reading note was served twice: %d %.300s", c, body)
		}
		t.Logf("smoke test passed (enclosed %s: read-only boot, ping, client served, note stored and read once; user %s)", t.Want, u)
	})
}
