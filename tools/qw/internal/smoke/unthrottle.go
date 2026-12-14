package smoke

func init() {
	register("unthrottle", func(t *T) {
		out := t.Run("version")
		t.Logf("unthrottle version: %s", out)
		t.WantVersion(out)
		// both roles are compiled in and parse their flags
		t.Contains(t.Run("agent", "--help"), "--cgroup-root", "agent flags missing")
		t.Contains(t.Run("operator", "--help"), "--alertmanager-url", "operator flags missing")
		// the agent refuses to start without its node name: usage error, exit 2
		msg, code := t.RunCode(nil, "agent")
		if code != 2 {
			t.Fatalf("agent without NODE_NAME: want exit 2, got %d: %s", code, msg)
		}
		t.Contains(msg, "NODE_NAME", "agent usage error does not name NODE_NAME")
		u := t.User("1001")
		t.Logf("smoke test passed (nonroot user: %s)", u)
	})
}
