package smoke

func init() {
	register("qwdiff", func(t *T) {
		out := t.Run("-version")
		t.Logf("qwdiff version: %s", out)
		t.WantVersion(out)
		// the CVE side needs the bundled trivy
		t.Contains(t.RunEntry("/usr/bin/trivy", "--version"), "Version:", "trivy missing from the image")
		// no images given: usage error, exit 2
		msg, code := t.RunCode(nil)
		if code != 2 {
			t.Fatalf("no arguments: want exit 2, got %d: %s", code, msg)
		}
		u := t.User("1001")
		t.Logf("smoke test passed (nonroot user: %s)", u)
	})
}
