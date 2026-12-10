package smoke

import (
	"net/http"
	"strings"
	"time"
)

const scrutinyInfluxDB = "ghcr.io/quenchworks/images/influxdb@sha256:5060a51507815d3dc378f90b7ba243165082e9dbb424321c97f926a91b611257"

func init() {
	// Read-only root, nonroot, against the catalog's InfluxDB 2 left un-onboarded, so Scrutiny runs its first-time
	// setup itself. Checks: both binaries and smartctl report versions, /api/health passes (SQLite and InfluxDB
	// reachable), the built frontend is served, a device registered through the collector's API (with the
	// scrutiny_uuid the collector generates; without one Scrutiny skips it) shows in
	// /api/summary, and after a restart on the same volume the device is still there.
	register("scrutiny", func(t *T) {
		const base = "http://127.0.0.1:18204"
		const wwn = "0x5000c500a1b2c3d4"
		u := t.User("1001")
		for _, b := range []string{"/opt/scrutiny/bin/scrutiny", "/opt/scrutiny/bin/scrutiny-collector-metrics"} {
			t.Contains(t.RunEntry(b, "--version"), t.Want, b+" --version")
		}
		t.Contains(t.RunEntry("/usr/sbin/smartctl", "--version"), "smartctl", "smartctl --version")

		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		db := t.Name("influx")
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "influx", "--read-only",
			"--tmpfs", "/tmp:rw,mode=1777", "--tmpfs", "/var/lib/influxdb2:rw,mode=0700,uid=1001,gid=1001",
			"--tmpfs", "/etc/influxdb2:rw,mode=0700,uid=1001,gid=1001", "-p", "127.0.0.1:18205:8086", scrutinyInfluxDB)
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.waitFor(90, 2*time.Second, db, "influxd did not become healthy", func() bool {
			_, h := Get("http://127.0.0.1:18205/health")
			return strings.Contains(h, `"status":"pass"`)
		})

		vol := t.Name("config")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/opt/scrutiny/config",
			"-p", "127.0.0.1:18204:8080", "-e", "SCRUTINY_WEB_INFLUXDB_HOST=influx",
			"-e", "SCRUTINY_WEB_INFLUXDB_INIT_USERNAME=admin", "-e", "SCRUTINY_WEB_INFLUXDB_INIT_PASSWORD=Quench-Smoke-2026-pw"}
		start := func(name string) {
			t.Start(name, flags)
			for i := 0; i < 60; i++ {
				if c, _ := Get(base + "/api/health"); c == http.StatusOK {
					return
				}
				time.Sleep(2 * time.Second)
			}
			_, body := Get(base + "/api/health")
			t.Fatalf("scrutiny /api/health did not pass:\n%s\n%s", body, t.Logs(name))
		}
		summary := func() string {
			c, s := Get(base + "/api/summary")
			if c != http.StatusOK {
				t.Fatalf("/api/summary answered %d:\n%.400s", c, s)
			}
			return s
		}
		name := t.Name("")
		start(name)
		if c, body := Get(base + "/web/"); c != http.StatusOK || !strings.Contains(body, "<app-root") {
			t.Fatalf("the frontend answered %d:\n%.400s", c, body)
		}
		reg := `{"data":[{"scrutiny_uuid":"7a1c3f52-9d0e-4b6a-8c2f-5e4d3b2a1f00","wwn":"` + wwn + `","device_name":"sda","device_type":"ata","model_name":"Quench Smoke Disk","serial_number":"QW0001","capacity":1000204886016}]}`
		if c, r := DoH("POST", base+"/api/devices/register", reg, map[string]string{"Content-Type": "application/json"}); c != http.StatusOK {
			t.Fatalf("device register answered %d:\n%.400s\n%s", c, r, t.Logs(name))
		}
		t.Contains(summary(), wwn, "the registered device in /api/summary")
		docker("rm", "-f", name)
		start(t.Name("again"))
		t.Contains(summary(), wwn, "the device in /api/summary after a restart")
		t.Logf("smoke test passed (scrutiny %s: web, collector and smartctl versions, read-only boot that onboards InfluxDB itself, health, frontend, device registered through the collector API, kept across a restart; user %s)", t.Want, u)
	})
}
