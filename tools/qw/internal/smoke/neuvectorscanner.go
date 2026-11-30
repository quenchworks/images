package smoke

func init() {
	register("neuvector-scanner", func(t *T) {
		// -v loads the bundled DB and prints its version, which is the image version
		out := t.RunEntry("/usr/local/bin/scanner", "-v", "-d", "/etc/neuvector/db/")
		ver := t.Match(out, `CVE database version: (\d+\.\d+)`, "scanner -v")
		t.Logf("bundled CVE database %s", ver)
		t.WantVersion(ver)
		u := t.User("1001")
		t.Logf("smoke test passed (DB %s, nonroot user: %s)", ver, u)
	})
}
