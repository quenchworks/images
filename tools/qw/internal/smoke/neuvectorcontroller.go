package smoke

func init() {
	register("neuvector-controller", func(t *T) {
		// the controller has no version flag; the release is stamped into version.go
		stamped := t.RunEntry("/usr/bin/grep", "-a", "-o", "-m1", t.Want, "/usr/local/bin/controller")
		t.WantVersion(stamped)
		consul := t.Match(t.RunEntry("/usr/local/bin/consul", "version"), `Consul v(\S+)`, "consul version")
		t.Logf("bundled Consul %s", consul)
		if consul != "1.16.4" {
			t.Fatalf("expected the MPL Consul 1.16.4 line, got %s", consul)
		}
		opa := t.Match(t.RunEntry("/usr/local/bin/opa", "version"), `(?m)^Version:\s*(\S+)`, "opa version")
		t.Logf("opa %s", opa)
		t.RunEntry("/usr/local/bin/upgrader", "-h")
		u := t.User("1001")
		t.Logf("smoke test passed (controller %s, nonroot user: %s)", t.Want, u)
	})
}
