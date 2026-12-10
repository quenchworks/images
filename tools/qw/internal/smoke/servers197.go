package smoke

import (
	"strings"
)

func init() {
	// Read-only root, nonroot, /config on a volume, as the chart runs it. Checks: the release version, the web
	// server answers /status, the API key Tautulli generated into config.ini is accepted and a wrong one is
	// refused, and after a restart the same key still works (config.ini and the database persisted).
	register("tautulli", func(t *T) {
		const base = "http://127.0.0.1:18207"
		py := []string{"--entrypoint", "/opt/tautulli/bin/python", "-w", "/app"}
		v, err := t.RunFlags(py, "-c", "import sys; sys.path.insert(0, 'lib'); from plexpy import version; print(version.PLEXPY_RELEASE_VERSION)")
		if err != nil {
			t.Fatalf("version: %v\n%s", err, v)
		}
		if v = strings.TrimSpace(v); t.Want != "" && v != "v"+t.Want {
			t.Fatalf("Tautulli %s, expected v%s", v, t.Want)
		}

		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/config", "-p", "127.0.0.1:18207:8181"}
		start := func(name string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/status", 60, name)
		}
		name := t.Name("")
		start(name)

		var key string
		t.waitFor(20, 1e9, name, "no API key in /config/config.ini", func() bool {
			out, err := t.RunFlags(append([]string{"-v", vol + ":/config"}, py...), "-c",
				"import configobj; print(configobj.ConfigObj('/config/config.ini')['General']['api_key'])")
			key = strings.TrimSpace(out)
			return err == nil && len(key) >= 32
		})
		api := func(k string) string {
			_, body := Get(base + "/api/v2?apikey=" + k + "&cmd=status")
			return body
		}
		t.Contains(api(key), `"result": "success"`, "API status with the generated key")
		if b := api("wrong-key"); strings.Contains(b, `"result": "success"`) {
			t.Fatalf("a wrong API key was accepted:\n%.300s", b)
		}
		if _, page := Get(base + "/welcome"); !strings.Contains(page, "<html") {
			t.Fatalf("the setup wizard is not served:\n%.300s\n%s", page, t.Logs(name))
		}

		docker("rm", "-f", name)
		again := t.Name("again")
		start(again)
		t.Contains(api(key), `"result": "success"`, "API status with the same key after a restart")
		t.Logf("smoke test passed (tautulli %s: read-only root on /config, /status, API key generated, checked and kept across a restart, setup wizard)", v)
	})
}
