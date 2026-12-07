package smoke

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// hexCommand posts one command to the HexStrike API with the given Authorization header and returns the
// status and the decoded result (stdout, success).
func hexCommand(base, auth, cmd string) (int, map[string]any) {
	b, _ := json.Marshal(map[string]any{"command": cmd, "use_cache": false})
	req, _ := http.NewRequest("POST", base+"/api/command", strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	c := &http.Client{Timeout: 2 * time.Minute}
	r, err := c.Do(req)
	if err != nil {
		return 0, nil
	}
	defer r.Body.Close()
	raw, _ := io.ReadAll(r.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return r.StatusCode, out
}

func init() {
	// On a read-only rootfs: the server refuses to listen off loopback without HEXSTRIKE_API_TOKEN (the
	// QuenchWorks patch); with one, /health is open, /api/command refuses a missing or wrong token and
	// runs a shell command and a bundled tool (nuclei) with the right one; the MCP client starts.
	register("hexstrike-ai", func(t *T) {
		const base = "http://127.0.0.1:18888"
		const token = "smoke-token-2026"
		u := t.User("1001")
		out, rc := t.RunCode([]string{"--entrypoint", "/usr/bin/hexstrike-mcp"}, "--help")
		if rc != 0 {
			t.Fatalf("hexstrike-mcp --help failed (%d):\n%s", rc, out)
		}
		t.Contains(out, "--server", "hexstrike-mcp --help")
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--tmpfs", "/var/lib/hexstrike:rw,uid=1001,gid=1001"}
		out, rc = t.RunCode(flags)
		if rc == 0 || !strings.Contains(out, "refusing to serve command execution without authentication") {
			t.Fatalf("the server started on 0.0.0.0 without a token (rc %d):\n%s", rc, out)
		}
		name := t.Name("")
		t.Start(name, append(flags, "-e", "HEXSTRIKE_API_TOKEN="+token, "-p", "127.0.0.1:18888:8888"))
		t.WaitHTTP(base+"/health", 90, name)
		if c, _ := hexCommand(base, "", "echo hi"); c != http.StatusUnauthorized {
			t.Fatalf("/api/command without a token answered %d", c)
		}
		if c, _ := hexCommand(base, "Bearer wrong-token", "echo hi"); c != http.StatusUnauthorized {
			t.Fatalf("/api/command with a wrong token answered %d", c)
		}
		for cmd, want := range map[string]string{"echo quench-smoke-$((40+2))": "quench-smoke-42", "nuclei -version 2>&1": "Nuclei Engine Version"} {
			c, res := hexCommand(base, "Bearer "+token, cmd)
			stdout, _ := res["stdout"].(string)
			if c != http.StatusOK || !strings.Contains(stdout, want) {
				t.Fatalf("/api/command %q: %d %v\n%s", cmd, c, res, t.Logs(name))
			}
		}
		t.Logf("smoke test passed (hexstrike-ai %s: refuses an unauthenticated non-loopback start, token required on /api/command, runs a shell command and nuclei through the API, MCP client starts; user %s)", t.Want, u)
	})
}
