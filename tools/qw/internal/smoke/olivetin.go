package smoke

import (
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	// The image's own configuration lets nobody in without the password from the environment. With a configuration of
	// your own, a command gets checked arguments and the tools, and never the password.
	register("olivetin", func(t *T) {
		u := t.User("1001")
		const pw = "Quench-CI-OliveTin-2026"
		const api = "/api/olivetin.api.v1.OliveTinApiService/"
		base := "http://127.0.0.1:18137"
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-p", "127.0.0.1:18137:1337", "-e", "OLIVETIN_ADMIN_PASSWORD=" + pw}
		var client *http.Client
		fresh := func() {
			jar, _ := cookiejar.New(nil)
			client = &http.Client{Jar: jar, Timeout: 30 * time.Second}
		}
		call := func(method, body string) (int, string) {
			req, _ := http.NewRequest("POST", base+api+method, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			saved := insecure
			insecure = client
			defer func() { insecure = saved }()
			return insecureDo(req)
		}
		login := func(user, pass string) bool {
			fresh()
			c, b := call("LocalUserLogin", `{"username":"`+user+`","password":"`+pass+`"}`)
			return c == 200 && strings.Contains(b, `"success":true`)
		}
		run := func(id, args string) (int, string) {
			return call("StartActionAndWait", `{"actionId":"`+id+`","arguments":[`+args+`]}`)
		}

		name := t.Name("")
		t.Start(name, flags)
		t.WaitHTTP(base+"/readyz", 60, name)
		t.Contains(t.Logs(name), t.Want, "the version is not in the log")
		page := t.WaitHTTP(base+"/", 5, name)
		js := t.Match(page, `assets/[A-Za-z0-9_.-]+\.js`, "the web app's script")
		t.WaitHTTP(base+"/"+js, 5, name)
		fresh()
		if c, b := run("disk-space", ""); c == 200 {
			t.Fatalf("a guest ran a command: %s", b)
		}
		if c, b := call("GetDashboard", "{}"); c == 200 {
			t.Fatalf("a guest sees the actions: %s", b)
		}
		for _, p := range [][2]string{{"admin", "wrong"}, {"admin", ""}, {"root", pw}} {
			if login(p[0], p[1]) {
				t.Fatalf("%s signs in with %q", p[0], p[1])
			}
		}
		if !login("admin", pw) {
			t.Fatalf("the admin cannot sign in\n%s", t.Logs(name))
		}
		if c, b := run("disk-space", ""); c != 200 || !strings.Contains(b, "Filesystem") {
			t.Fatalf("the button does not run its command: %d %s\n%s", c, b, t.Logs(name))
		}
		docker("rm", "-f", name)

		closed := t.Name("closed")
		t.Start(closed, flags[:len(flags)-2])
		t.WaitHTTP(base+"/readyz", 60, closed)
		for _, p := range []string{"", pw} {
			if login("admin", p) {
				t.Fatalf("without a password in the environment %q signs in", p)
			}
		}
		docker("rm", "-f", closed)

		cfg, err := os.ReadFile("../../apps/olivetin/olivetin-default.yaml")
		if err != nil {
			t.Fatalf("%v", err)
		}
		dir := t.TempDir()
		own := string(cfg) + `
  - id: greet
    title: Greet
    shell: echo "hello {{ who }}"
    arguments:
      - { name: who, type: ascii_identifier }
  - id: tools
    title: Tools
    shell: env; for t in bash curl git jq kubectl ssh; do command -v $t >/dev/null || echo "missing $t"; done; kubectl version --client; id -u
`
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(own), 0o644); err != nil {
			t.Fatalf("%v", err)
		}
		mine := t.Name("own")
		t.Start(mine, append(flags, "-v", dir+":/config:ro"))
		t.WaitHTTP(base+"/readyz", 60, mine)
		if !login("admin", pw) {
			t.Fatalf("the admin cannot sign in\n%s", t.Logs(mine))
		}
		if c, b := run("greet", `{"name":"who","value":"quench"}`); c != 200 || !strings.Contains(b, "hello quench") {
			t.Fatalf("greet: %d %s", c, b)
		}
		if _, b := run("greet", `{"name":"who","value":"x; id"}`); strings.Contains(b, "uid=") || strings.Contains(b, "hello x") {
			t.Fatalf("an argument that breaks its rule reached the shell: %s", b)
		}
		c, b := run("tools", "")
		if c != 200 || !strings.Contains(b, "Client Version") || !strings.Contains(b, "1001") || strings.Contains(b, "missing ") {
			t.Fatalf("the tools for the commands: %d %s", c, b)
		}
		if strings.Contains(b, pw) || strings.Contains(t.Logs(mine), pw) {
			t.Fatalf("the password reaches a command or the log")
		}
		docker("rm", "-f", mine)
		t.Logf("smoke test passed (olivetin %s: read-only; guests, wrong passwords and a missing password refused, the admin runs a command, a bad argument never reaches the shell, the password reaches no command; user %s)", t.Want, u)
	})
}
