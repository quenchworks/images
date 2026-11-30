package smoke

import "strings"

func init() {
	register("neuvector-enforcer", func(t *T) {
		// the agent has no version flag; the release is stamped into version.go
		t.WantVersion(t.RunEntry("/usr/bin/grep", "-a", "-o", "-m1", t.Want, "/usr/local/bin/agent"))
		consul := t.Match(t.RunEntry("/usr/local/bin/consul", "version"), `Consul v(\S+)`, "consul version")
		if consul != "1.16.4" {
			t.Fatalf("expected the MPL Consul 1.16.4 line, got %s", consul)
		}
		// dp links vectorscan, liburcu and netfilter_queue; the loader refuses to start it
		// when one is missing, whatever dp itself does with -h
		for _, bin := range []string{"/usr/local/bin/dp", "/usr/local/bin/nstools", "/usr/local/bin/monitor"} {
			if out := t.RunEntryAny(bin, "-h"); strings.Contains(out, "error while loading shared libraries") {
				t.Fatalf("%s cannot load:\n%s", bin, out)
			}
		}
		t.Logf("smoke test passed (enforcer %s, Consul %s)", t.Want, consul)
	})
}
