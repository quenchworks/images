package smoke

import (
	"net/smtp"
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot, data on a named volume: the server reports its version, serves the client,
	// captures a message sent over SMTP on :2525, lists it through the API, and still has it after a restart.
	register("smtp4dev", func(t *T) {
		const base = "http://127.0.0.1:18189"
		u := t.User("1001")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		start := func(name string) {
			t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/smtp4dev",
				"-p", "127.0.0.1:18189:8080", "-p", "127.0.0.1:18190:2525"})
			t.waitFor(90, time.Second, name, "the server never answered /api/version", func() bool {
				if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
					t.Fatalf("smtp4dev exited\n%s", t.Logs(name))
				}
				c, body := Get(base + "/api/version")
				return c == 200 && strings.Contains(body, t.Want)
			})
		}
		first := t.Name("1")
		start(first)
		if c, body := Get(base + "/"); c != 200 || !strings.Contains(body, "<html") {
			t.Fatalf("client page: %d %.300s", c, body)
		}
		msg := "From: smoke@example.com\r\nTo: alice@example.com\r\nSubject: quench smoke 187\r\n\r\nhello\r\n"
		if err := smtp.SendMail("127.0.0.1:18190", nil, "smoke@example.com", []string{"alice@example.com"}, []byte(msg)); err != nil {
			t.Fatalf("smtp send: %v\n%s", err, t.Logs(first))
		}
		listed := func() bool { _, body := Get(base + "/api/messages"); return strings.Contains(body, "quench smoke 187") }
		t.waitFor(20, time.Second, first, "the message is not listed", listed)
		t.Docker("rm", "-f", first)
		second := t.Name("2")
		start(second)
		if !listed() {
			_, body := Get(base + "/api/messages")
			t.Fatalf("the message did not survive a restart: %.300s", body)
		}
		t.Logf("smoke test passed (smtp4dev %s: read-only boot, version, client page, SMTP capture listed and kept across a restart; user %s)", t.Want, u)
	})
}
