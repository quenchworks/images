package smoke

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	// graph-node on a local object store: an edge written over the HTTP Cypher API must read back, a wrong
	// token must be refused, the edge must survive a restart, and no usage report may be sent.
	register("hydradb", func(t *T) {
		const base = "http://127.0.0.1:18923"
		const token = "quench-smoke-token-0123456789abcdef"
		u := t.User("1001")
		dir := t.TempDir()
		os.Chmod(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "auth-token"), []byte(token+"\n"), 0o644)
		name := t.Name("")
		t.Start(name, []string{"-p", "127.0.0.1:18923:8443", "-v", dir + ":/run/hydradb:ro",
			"-e", "CLOUD_PROVIDER=local", "-e", "LOCAL_PATH=/var/lib/hydradb",
			"-e", "GRAPH_ALLOW_PLAINTEXT=true", "-e", "GRAPH_AUTH_TOKEN_FILE=/run/hydradb/auth-token"})
		t.WaitHTTP(base+"/healthz", 90, name)
		q := func(tok, cypher string) (int, string) {
			body := `{"cell_id":"cell-0","query":"` + cypher + `"}`
			return DoH("POST", base+"/v1/graphs/default/query", body,
				map[string]string{"Authorization": "Bearer " + tok, "Content-Type": "application/json"})
		}
		if c, b := q(token, "MERGE (a {id: 999999})-[:SMOKE]->(b {id: 999998})"); c != 200 {
			t.Fatalf("write: %d %s\n%s", c, b, t.Logs(name))
		}
		read := func() string {
			c, b := q(token, "MATCH (a {id: 999999})-[:SMOKE]->(b) RETURN b.id AS id")
			if c != 200 {
				t.Fatalf("read: %d %s\n%s", c, b, t.Logs(name))
			}
			return b
		}
		t.Contains(read(), `{"type":"vertex_id","value":999998}`, "the edge reads back")
		if c, _ := q("wrong-token-wrong-token-wrong-token", "MATCH (a) RETURN a LIMIT 1"); c != 401 && c != 403 {
			t.Fatalf("a wrong token got %d, want 401 or 403", c)
		}
		t.Docker("restart", "-t", "30", name)
		t.WaitHTTP(base+"/healthz", 90, name)
		var after string
		for i := 0; i < 20; i++ {
			if after = read(); strings.Contains(after, `"value":999998`) {
				break
			}
			time.Sleep(time.Second)
		}
		t.Contains(after, `{"type":"vertex_id","value":999998}`, "the edge after a restart")
		logs := t.Logs(name)
		if strings.Contains(logs, "telemetry.hydradb.com") || strings.Contains(logs, "usage reporting enabled") {
			t.Fatalf("usage reporting is on:\n%s", logs)
		}
		t.Logf("smoke test passed (hydradb %s: Cypher write and read over HTTP on a local object store, wrong token refused, kept across a restart, usage reports off; user %s)", t.Want, u)
	})
}
