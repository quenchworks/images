package smoke

import "time"

func init() {
	register("atuin", func(t *T) {
		out := t.Run("--version")
		t.Contains(out, "atuin-server ", "atuin-server --version")
		t.WantVersion(out)
		u := t.User("1001")
		// read-only rootfs with the two writable mounts the chart gives it; registration open for the test
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { t.Docker("volume", "rm", "-f", vol) })
		flags := []string{"--read-only", "--tmpfs", "/config:rw,mode=1777", "-v", vol + ":/data",
			"-e", "ATUIN_OPEN_REGISTRATION=true", "-p", "127.0.0.1:18888:8888"}
		const base = "http://127.0.0.1:18888"
		up := func(name string) {
			t.Start(name, flags)
			t.waitFor(60, time.Second, name, "atuin-server did not answer on /", func() bool {
				if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
					t.Fatalf("container exited\n%s", t.Logs(name))
				}
				c, _ := Get(base + "/")
				return c == 200
			})
		}
		first := t.Name("")
		up(first)
		_, root := Get(base + "/")
		t.Contains(root, `"version":`, "GET / reports a version")
		t.WantVersion(root)
		user := `{"username":"smoke","email":"smoke@example.com","password":"smoke-password-0123"}`
		if c, body := Post(base+"/register", "application/json", user); c != 200 {
			t.Fatalf("POST /register: HTTP %d %s", c, body)
		}
		// the account lives in SQLite on the volume: a fresh container logs in with it
		t.Docker("rm", "-f", first)
		up(t.Name("again"))
		c, body := Post(base+"/login", "application/json", `{"username":"smoke","password":"smoke-password-0123"}`)
		if c != 200 {
			t.Fatalf("POST /login after a restart: HTTP %d %s", c, body)
		}
		t.Contains(body, `"session"`, "login returns a session")
		t.Logf("smoke test passed (nonroot user: %s)", u)
	})
}
