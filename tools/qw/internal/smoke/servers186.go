package smoke

import (
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot, data on a named volume: the server reports its version, serves the garage page,
	// adds a vehicle through the API, and still lists it after a restart on the same volume.
	register("lubelogger", func(t *T) {
		const base = "http://127.0.0.1:18188"
		u := t.User("1001")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		start := func(name string) {
			t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/App/data", "-p", "127.0.0.1:18188:8080"})
			t.waitFor(90, time.Second, name, "the server never answered /api/version", func() bool {
				if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
					t.Fatalf("lubelogger exited\n%s", t.Logs(name))
				}
				c, body := Get(base + "/api/version")
				return c == 200 && strings.Contains(body, `"`+t.Want+`"`)
			})
		}
		first := t.Name("1")
		start(first)
		if c, body := Get(base + "/"); c != 200 || !strings.Contains(body, "<html") {
			t.Fatalf("garage page: %d %.300s", c, body)
		}
		car := `{"Year":"2019","Make":"Quenchmobile","Model":"Smoke","Identifier":"LicensePlate","LicensePlate":"QW-186","FuelType":"Gasoline"}`
		if c, body := Post(base+"/api/vehicles/add", "application/json", car); c != 200 {
			t.Fatalf("add vehicle: %d %.300s", c, body)
		}
		if _, body := Get(base + "/api/vehicles"); !strings.Contains(body, "Quenchmobile") {
			t.Fatalf("the vehicle is not listed: %.300s", body)
		}
		t.Docker("rm", "-f", first)
		second := t.Name("2")
		start(second)
		if _, body := Get(base + "/api/vehicles"); !strings.Contains(body, "Quenchmobile") {
			t.Fatalf("the vehicle did not survive a restart: %.300s", body)
		}
		t.Logf("smoke test passed (lubelogger %s: read-only boot, version, garage page, vehicle added and kept across a restart; user %s)", t.Want, u)
	})
}
