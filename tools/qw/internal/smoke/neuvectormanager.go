package smoke

import (
	"strings"
	"time"
)

func init() {
	register("neuvector-manager", func(t *T) {
		name := t.Name("")
		// the console serves the UI over TLS on :8443 before any controller answers
		t.Start(name, []string{"-p", "127.0.0.1:8443:8443", "-e", "CTRL_SERVER_IP=127.0.0.1"})
		var code int
		var body string
		t.waitFor(90, 2*time.Second, name, "console (:8443) did not answer", func() bool {
			code, _, body = getH(insecure, "https://127.0.0.1:8443/")
			return code == 200
		})
		if !strings.Contains(strings.ToLower(body), "<app-root") && !strings.Contains(body, "NeuVector") {
			t.Fatalf("/ is not the console UI:\n%.400s", body)
		}
		u := t.User("1001")
		t.Logf("smoke test passed (console HTTP %d, nonroot user: %s)", code, u)
	})
}
