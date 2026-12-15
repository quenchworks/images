package smoke

import (
	"strings"
	"time"
)

// alertmanager 0.34.2 from this catalog, the source karma reads
const karmaAlertmanager = "ghcr.io/quenchworks/images/alertmanager@sha256:08877a0a36343f9817360c0f5676fb3a73a04c6a2f019a9480b506db69d079b8"

func init() {
	// On a read-only root against a real Alertmanager: the stamped version, the UI page, /health, and an alert
	// posted to Alertmanager showing up in karma's own API.
	register("karma", func(t *T) {
		t.User("1001")
		v := strings.TrimSpace(t.RunEntry("/usr/bin/karma", "--version"))
		if t.Want != "" && v != "v"+t.Want {
			t.Fatalf("karma --version = %q, want v%s", v, t.Want)
		}

		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		am := t.Name("am")
		t.Docker("run", "-d", "--name", am, "--network", net, "--network-alias", "am", "--read-only", "--tmpfs", "/tmp",
			"-e", "AM_STORAGE_PATH=/tmp", "-p", "127.0.0.1:19093:9093", karmaAlertmanager)
		t.Cleanup(func() { docker("rm", "-f", am) })
		t.waitFor(60, time.Second, am, "alertmanager never ready", func() bool { c, _ := Get("http://127.0.0.1:19093/-/ready"); return c == 200 })
		alert := `[{"labels":{"alertname":"QuenchKarmaSmoke","severity":"warning"},"annotations":{"summary":"smoke"}}]`
		if c, b, _ := psiDo("POST", "http://127.0.0.1:19093/api/v2/alerts", alert, map[string]string{"Content-Type": "application/json"}); c != 200 {
			t.Fatalf("posting the alert: %d %s", c, b)
		}

		app := t.Name("")
		t.Start(app, []string{"--network", net, "--read-only", "-p", "127.0.0.1:19080:8080"},
			"--alertmanager.uri=http://am:9093", "--alertmanager.name=am", "--alertmanager.interval=5s")
		const base = "http://127.0.0.1:19080"
		t.waitFor(60, time.Second, app, "/health never answered", func() bool { c, _ := Get(base + "/health"); return c == 200 })
		if c, b := Get(base + "/"); c != 200 || !strings.Contains(b, "<title>karma</title>") {
			t.Fatalf("UI page: %d", c)
		}
		// karma polls Alertmanager every interval: the alert reaches its label index within a few polls
		t.waitFor(30, 2*time.Second, app, "the alert never reached karma", func() bool {
			c, b := Get(base + "/labelValues.json?name=alertname")
			return c == 200 && strings.Contains(b, "QuenchKarmaSmoke")
		})
	})
}
