package smoke

import (
	"strings"
	"time"
)

func init() {
	// Apicurio Registry on a read-only root with in-memory H2: readiness, the version, then an artifact created
	// through the v3 API and read back, and the same schema served by the Confluent-compatible API.
	register("apicurio-registry", func(t *T) {
		t.User("1001")
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp", "-p", "127.0.0.1:18089:8080", "-p", "127.0.0.1:19089:9000"})
		const base = "http://127.0.0.1:18089"
		// health lives on the Quarkus management interface, port 9000
		t.waitFor(120, time.Second, name, "/health/ready never answered 200", func() bool {
			c, _ := Get("http://127.0.0.1:19089/health/ready")
			return c == 200
		})
		if c, b := Get(base + "/apis/registry/v3/system/info"); c != 200 || (t.Want != "" && !strings.Contains(b, `"version":"`+t.Want+`"`)) {
			t.Fatalf("system/info: %d %s (want version %s)", c, b, t.Want)
		}
		const schema = `{\"type\":\"record\",\"name\":\"QwSmoke\",\"fields\":[{\"name\":\"id\",\"type\":\"string\"}]}`
		body := `{"artifactId":"qw-smoke","artifactType":"AVRO","firstVersion":{"content":{"content":"` + schema + `","contentType":"application/json"}}}`
		if c, b := Post(base+"/apis/registry/v3/groups/default/artifacts", "application/json", body); c != 200 {
			t.Fatalf("create artifact: %d %s", c, b)
		}
		if c, b := Get(base + "/apis/registry/v3/groups/default/artifacts/qw-smoke/versions/branch=latest/content"); c != 200 || !strings.Contains(b, "QwSmoke") {
			t.Fatalf("read artifact: %d %s", c, b)
		}
		if c, b := Get(base + "/apis/ccompat/v7/subjects"); c != 200 || !strings.Contains(b, "qw-smoke") {
			t.Fatalf("ccompat subjects: %d %s", c, b)
		}
	})
}
