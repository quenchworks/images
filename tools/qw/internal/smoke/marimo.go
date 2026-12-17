package smoke

import "strings"

func init() {
	// On a read-only rootfs with /notebooks on a volume: the editing server runs as uid 1001, /health answers,
	// the API refuses a request without the token and serves one with it, / shows the login form, the UI ships
	// its built assets, and a notebook written to the volume is read by marimo export and runs its cell (42).
	register("marimo", func(t *T) {
		const base = "http://127.0.0.1:18271"
		const token = "smoke-token-1f3a"
		t.User("1001")
		vol := t.Name("nb")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--tmpfs", "/home/marimo:rw,uid=1001,gid=1001",
			"-v", vol + ":/notebooks", "-p", "127.0.0.1:18271:8080"},
			"edit", "--headless", "--host", "0.0.0.0", "-p", "8080", "--skip-update-check", "--token-password", token, "/notebooks")
		t.WaitHTTP(base+"/health", 90, name)

		if c, _ := Get(base + "/api/status"); c != 401 && c != 403 {
			t.Fatalf("/api/status without a token answered %d, want 401 or 403\n%s", c, t.Logs(name))
		}
		if c, b := Get(base + "/api/status?access_token=" + token); c != 200 {
			t.Fatalf("/api/status with the token answered %d\n%s\n%s", c, b, t.Logs(name))
		}
		// the page itself takes the token through its login form, not the query string
		if c, b := Get(base + "/"); c != 200 || !strings.Contains(b, `action="/auth/login"`) {
			t.Fatalf("/ without a session answered %d without the login form\n%.400s", c, b)
		}
		js := t.Docker("exec", name, "python3", "-c",
			"import glob, marimo, os; d = os.path.dirname(marimo.__file__) + '/_static'; print(len(glob.glob(d + '/assets/*.js')), open(d + '/index.html').read().count('/assets/'))")
		if f := strings.Fields(js); len(f) != 2 || f[0] == "0" || f[1] == "0" {
			t.Fatalf("the built UI is missing its assets (js files, index.html references): %s", js)
		}

		nb := "import marimo\napp = marimo.App()\n\n@app.cell\ndef _():\n    x = 6 * 7\n    print(f\"answer={x}\")\n    return (x,)\n\nif __name__ == \"__main__\":\n    app.run()\n"
		t.Docker("exec", name, "python3", "-c", "import sys; open('/notebooks/smoke.py','w').write(sys.argv[1])", nb)
		out := t.Docker("exec", name, "marimo", "export", "script", "/notebooks/smoke.py")
		if !strings.Contains(out, "6 * 7") {
			t.Fatalf("marimo export script did not read the notebook:\n%s", out)
		}
		out = t.Docker("exec", name, "python3", "/notebooks/smoke.py")
		if !strings.Contains(out, "answer=42") {
			t.Fatalf("the notebook did not run its cell:\n%s", out)
		}
		t.Logf("marimo: token enforced, UI assets served, notebook ran (answer=42)")
	})
}
