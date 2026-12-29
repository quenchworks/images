package smoke

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs with DAGU_HOME on a volume: the first admin comes from the environment and closes the setup
	// API, strangers and a wrong password are refused, a workflow made over the API runs its steps with bash, jq and
	// git, a schedule starts a workflow by itself, and the account and the history survive a restart.
	register("dagu", func(t *T) {
		const base = "http://127.0.0.1:18087/api/v1"
		const pw = "Smoke-Dagu-2026"
		u := t.User("1001")
		t.Contains(t.Run("version"), t.Want, "dagu version")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/var/lib/dagu", "-p", "127.0.0.1:18087:8080",
			"-e", "DAGU_AUTH_BUILTIN_INITIAL_ADMIN_USERNAME=admin", "-e", "DAGU_AUTH_BUILTIN_INITIAL_ADMIN_PASSWORD=" + pw}
		call := func(method, path, tok, body string) (int, string) {
			req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if tok != "" {
				req.Header.Set("Authorization", "Bearer "+tok)
			}
			return insecureDo(req)
		}
		login := func(pass string) (int, string) {
			c, b := call("POST", "/auth/login", "", `{"username":"admin","password":"`+pass+`"}`)
			var out struct {
				Token string `json:"token"`
			}
			_ = json.Unmarshal([]byte(b), &out)
			return c, out.Token
		}
		name := t.Name("")
		t.Start(name, flags)
		t.WaitHTTP(base+"/health", 60, name)
		if c, b := call("POST", "/auth/setup", "", `{"username":"evil","password":"Evil-Dagu-2026"}`); c < 400 {
			t.Fatalf("the setup API is open: %d %s", c, b)
		}
		if c, _ := call("GET", "/dags", "", ""); c != 401 {
			t.Fatalf("a stranger got %d for the workflows", c)
		}
		if c, _ := login("wrong-password-1"); c != 401 {
			t.Fatalf("a wrong password got %d", c)
		}
		c, tok := login(pw)
		if c != 200 || tok == "" {
			t.Fatalf("sign-in: %d\n%s", c, t.Logs(name))
		}
		add := func(dag, spec string) {
			b, _ := json.Marshal(map[string]string{"name": dag, "spec": spec})
			if c, r := call("POST", "/dags", tok, string(b)); c != 201 {
				t.Fatalf("create %s: %d %s", dag, c, r)
			}
		}
		add("smoke", "steps:\n  - name: one\n    command: bash -c 'git --version && echo {\\\"a\\\":41} > /tmp/x'\n  - name: two\n    command: bash -c 'test $(jq .a /tmp/x) = 41 && echo quench-step-ok'\n    depends: one\n")
		add("ticker", "schedule: \"* * * * *\"\nsteps:\n  - name: tick\n    command: echo tick\n")
		if c, r := call("POST", "/dags/smoke/start", tok, `{}`); c != 200 {
			t.Fatalf("start: %d %s", c, r)
		}
		ran := func(dag string) func() bool {
			return func() bool {
				_, r := call("GET", "/dag-runs/"+dag+"/latest", tok, "")
				return strings.Contains(r, `"statusLabel":"succeeded"`)
			}
		}
		t.waitFor(60, time.Second, name, "the workflow did not succeed", ran("smoke"))
		t.waitFor(130, time.Second, name, "the schedule started nothing", ran("ticker"))
		docker("rm", "-f", name)
		name = t.Name("again")
		t.Start(name, flags)
		t.WaitHTTP(base+"/health", 60, name)
		if c, tok = login(pw); c != 200 || !ran("smoke")() {
			t.Fatalf("after a restart: sign-in %d, or the history is gone\n%s", c, t.Logs(name))
		}
		t.Logf("smoke test passed (dagu %s: read-only boot, first admin from the environment, setup closed, strangers refused, a workflow and a schedule run, history kept across a restart; user %s)", t.Want, u)
	})
}
