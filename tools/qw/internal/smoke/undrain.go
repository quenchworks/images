package smoke

func init() {
	register("undrain", func(t *T) {
		out := t.Run("version")
		t.Logf("undrain version: %s", out)
		t.WantVersion(out)
		t.Contains(t.Run("operator", "--help"), "--after", "operator flags missing")
		t.Contains(t.Run("check", "--help"), "evicts nothing", "check help missing")
		u := t.User("1001")
		t.Logf("smoke test passed (nonroot user: %s)", u)
	})
}
