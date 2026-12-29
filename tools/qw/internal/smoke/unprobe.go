package smoke

func init() {
	register("unprobe", func(t *T) {
		out := t.Run("version")
		t.Logf("unprobe version: %s", out)
		t.WantVersion(out)
		t.Contains(t.Run("operator", "--help"), "--max-startup", "operator flags missing")
		t.Contains(t.Run("top", "--help"), "--namespace", "top flags missing")
		u := t.User("1001")
		t.Logf("smoke test passed (nonroot user: %s)", u)
	})
}
