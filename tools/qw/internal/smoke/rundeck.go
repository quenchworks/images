package smoke

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// rundeck: first start on a read-only root and an empty volume. Upstream's default logins must fail, the configured
// admin must work, a job must run through the shell, and a stored key must survive a restart without being on disk in
// clear text. The actuator must stay closed (the VEX file says so).
func init() {
	register("rundeck", func(t *T) {
		const b = "http://127.0.0.1:14440"
		t.User("1001")
		vol, name, pw := t.Name("vol"), t.Name(""), t.Name("pw")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("rm", "-f", name); docker("volume", "rm", vol) })
		var c *http.Client
		do := func(method, path, ct, body string) (int, string) {
			req, _ := http.NewRequest(method, b+path, strings.NewReader(body))
			req.Header.Set("Accept", "application/json")
			if ct != "" {
				req.Header.Set("Content-Type", ct)
			}
			r, err := c.Do(req)
			if err != nil {
				return 0, err.Error()
			}
			defer r.Body.Close()
			out, _ := io.ReadAll(r.Body)
			return r.StatusCode, string(out)
		}
		login := func(user, pass string) bool {
			jar, _ := cookiejar.New(nil)
			c = &http.Client{Jar: jar, Timeout: 30 * time.Second}
			do("POST", "/j_security_check", "application/x-www-form-urlencoded", url.Values{"j_username": {user}, "j_password": {pass}}.Encode())
			code, info := do("GET", "/api/50/system/info", "", "")
			return code == 200 && strings.Contains(info, `"rundeck"`)
		}
		start := func(env ...string) {
			t.Start(name, append([]string{"--read-only", "--tmpfs", "/tmp:exec,mode=1777", "-v", vol + ":/home/rundeck", "-p", "127.0.0.1:14440:4440"}, env...))
			// the login page answers before logins do
			t.waitFor(90, 2*time.Second, name, "rundeck never started", func() bool { return strings.Contains(t.Logs(name), "Grails application running") })
		}
		start("-e", "RUNDECK_ADMIN_PASSWORD="+pw, "-e", "RUNDECK_GRAILS_URL="+b)
		if login("admin", "admin") || login("user", "user") {
			t.Fatalf("an upstream default login works")
		}
		if !login("admin", pw) {
			t.Fatalf("the configured admin cannot log in\n%s", t.Logs(name))
		}
		_, info := do("GET", "/api/50/system/info", "", "")
		var si struct {
			System struct{ Rundeck struct{ Version string } }
		}
		json.Unmarshal([]byte(info), &si)
		if t.Want != "" && !strings.HasPrefix(si.System.Rundeck.Version, t.Want) {
			t.Fatalf("rundeck %q, expected %s", si.System.Rundeck.Version, t.Want)
		}
		if code, r := do("GET", "/actuator/env", "", ""); code == 200 {
			t.Fatalf("the actuator answers: %s", r)
		}
		if code, r := do("GET", "/monitoring/threaddump", "", ""); code != 404 {
			t.Fatalf("the thread dump answers: %d %.200s", code, r)
		}
		const secret = "smoke-secret-value"
		if code, r := do("POST", "/api/50/storage/keys/smoke", "application/x-rundeck-data-password", secret); code != 201 {
			t.Fatalf("storing a key: %d %s", code, r)
		}
		if code, r := do("POST", "/api/50/projects", "application/json", `{"name":"smoke"}`); code != 201 {
			t.Fatalf("creating a project: %d %s", code, r)
		}
		_, imp := do("POST", "/api/50/project/smoke/jobs/import", "application/yaml", "- name: hello\n  loglevel: INFO\n  sequence:\n    commands:\n    - exec: echo exec-$((40+2))\n    - script: echo script-$((40+3))\n")
		var jobs struct{ Succeeded []struct{ ID string } }
		if json.Unmarshal([]byte(imp), &jobs) != nil || len(jobs.Succeeded) != 1 {
			t.Fatalf("importing a job: %s", imp)
		}
		run := func() {
			_, r := do("POST", "/api/50/job/"+jobs.Succeeded[0].ID+"/run", "application/json", "{}")
			var ex struct{ ID json.Number }
			if json.Unmarshal([]byte(r), &ex) != nil || ex.ID == "" {
				t.Fatalf("running the job: %s", r)
			}
			var out string
			t.waitFor(30, time.Second, name, "the job never finished", func() bool {
				_, out = do("GET", "/api/50/execution/"+ex.ID.String()+"/output", "", "")
				return strings.Contains(strings.ReplaceAll(out, " ", ""), `"execCompleted":true`)
			})
			// the output ends before the execution is recorded as finished
			t.waitFor(30, time.Second, name, "the job was not recorded as succeeded", func() bool {
				_, st := do("GET", "/api/50/execution/"+ex.ID.String(), "", "")
				return strings.Contains(strings.ReplaceAll(st, " ", ""), `"status":"succeeded"`)
			})
			if !strings.Contains(out, "exec-42") || !strings.Contains(out, "script-43") {
				t.Fatalf("job output: %s", out)
			}
		}
		run()
		t.Docker("stop", "-t", "60", name)
		t.Docker("rm", "-f", name)
		start("-e", "RUNDECK_GRAILS_URL=https://ops.example.com", "-e", "RUNDECK_MONITORING_ENABLED=true")
		if !login("admin", pw) {
			t.Fatalf("the admin password changed on restart\n%s", t.Logs(name))
		}
		if code, r := do("GET", "/api/50/storage/keys/smoke", "", ""); code != 200 {
			t.Fatalf("the stored key is gone: %d %s", code, r)
		}
		run()
		if _, r := do("GET", "/api/50/projects", "", ""); !strings.Contains(r, "https://ops.example.com/") {
			t.Fatalf("the new address was not taken over: %s", r)
		}
		if code, _ := do("GET", "/monitoring/health/readiness", "", ""); code != 200 {
			t.Fatalf("monitoring stayed closed: %d", code)
		}
		if out := t.Docker("exec", name, "sh", "-c", "grep -rl "+secret+" /home/rundeck || true"); strings.TrimSpace(out) != "" {
			t.Fatalf("the stored key is in clear text in %s", out)
		}
		t.Logf("smoke test passed (rundeck %s, read-only root, default logins refused, monitoring closed, job run by exec and script, encrypted key kept across a restart)", si.System.Rundeck.Version)
	})
}
