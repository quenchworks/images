package smoke

func init() {
	register("unevict", func(t *T) {
		out := t.Run("version")
		t.Logf("unevict version: %s", out)
		t.WantVersion(out)
		t.Contains(t.Run("operator", "--help"), "--threshold", "operator flags missing")
		t.Contains(t.Run("top", "--help"), "--namespace", "top flags missing")
		u := t.User("1001")
		t.Logf("smoke test passed (nonroot user: %s)", u)
	})
}
