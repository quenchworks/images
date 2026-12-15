package smoke

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	// The dashboard against a dead API server: health answers, and the embedded assets are served.
	register("goldilocks", func(t *T) {
		u := t.User("1001")
		if v := t.Docker("run", "--rm", t.Image, "version"); t.Want != "" && !strings.Contains(v, t.Want) {
			t.Fatalf("version says %q, want %s", v, t.Want)
		}
		w := t.TempDir()
		b, _ := os.ReadFile(t.DeadKubeconfig())
		os.WriteFile(filepath.Join(w, "kc"), b, 0o644)
		n := t.Name("dash")
		t.Docker("create", "--name", n, "-p", "127.0.0.1:18947:8080", "-e", "KUBECONFIG=/work/kc", "--entrypoint", "/goldilocks", t.Image, "dashboard")
		t.Cleanup(func() { docker("rm", "-f", n) })
		t.Docker("cp", w+"/.", n+":/work")
		t.Docker("start", n)
		t.waitFor(30, time.Second, n, "dashboard /health never answered", func() bool {
			if s := t.Docker("inspect", "-f", "{{.State.Status}}", n); s != "running" {
				t.Fatalf("dashboard exited\n%s", t.Logs(n))
			}
			code, body := Get("http://127.0.0.1:18947/health")
			return code == 200 && strings.Contains(body, "OK")
		})
		if code, body := Get("http://127.0.0.1:18947/static/css/main.css"); code != 200 || len(body) < 100 {
			t.Fatalf("embedded main.css: %d, %d bytes", code, len(body))
		}
		t.Logf("smoke test passed (uid %s, dashboard up against a dead API server, embedded assets served)", u)
	})
}
