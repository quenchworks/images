package smoke

import "time"

func init() {
	register("immich-machine-learning", func(t *T) {
		// the native modules load: opencv (built here, no video I/O), onnxruntime, tokenizers
		out := t.RunEntry("/opt/venv/bin/python", "-c",
			"import cv2, onnxruntime, tokenizers; assert not hasattr(cv2, 'VideoCapture'); print(cv2.__version__, onnxruntime.get_available_providers())")
		t.Contains(out, "CPUExecutionProvider", "onnxruntime has no CPU provider")
		u := t.User("1001")

		// read-only root with the two writable mounts the chart gives it
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--tmpfs", "/cache:rw,uid=1001,gid=1001",
			"-p", "127.0.0.1:13003:3003"})
		const base = "http://127.0.0.1:13003"
		t.waitFor(120, time.Second, name, "immich_ml did not answer /ping", func() bool {
			if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
				t.Fatalf("container exited\n%s", t.Logs(name))
			}
			c, body := Get(base + "/ping")
			return c == 200 && body == "pong"
		})
		_, root := Get(base + "/")
		t.Contains(root, "Immich ML", "GET / body")
		t.Logf("smoke test passed (nonroot user: %s, %s)", u, out)
	})
}
