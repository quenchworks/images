package smoke

import (
	"encoding/base64"
	"strings"
	"time"
)

func init() {
	// SonarQube on its embedded H2: the web process must come UP, report the image's version, and
	// report GREEN health to the default admin. GREEN needs the embedded Elasticsearch, which is where
	// most of the jar surgery lives, so a broken swap fails here rather than in the chart gate.
	register("sonarqube", func(t *T) {
		const base = "http://127.0.0.1:19000"
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777",
			"--tmpfs", "/opt/sonarqube/data:rw,mode=1777", "--tmpfs", "/opt/sonarqube/logs:rw,mode=1777",
			"--tmpfs", "/opt/sonarqube/temp:rw,mode=1777", "--tmpfs", "/opt/sonarqube/extensions:rw,mode=1777",
			// a container cannot raise vm.max_map_count; the chart documents it for production
			"-e", "SONAR_ES_BOOTSTRAP_CHECKS_DISABLE=true", "-p", "127.0.0.1:19000:9000"})
		for i := 0; ; i++ {
			if _, b := Get(base + "/api/system/status"); strings.Contains(b, `"status":"UP"`) {
				break
			}
			if i == 100 {
				t.Fatalf("sonarqube did not come UP\n%s", t.Logs(name))
			}
			time.Sleep(3 * time.Second)
		}
		_, v := Get(base + "/api/server/version")
		if t.Want != "" && strings.TrimSpace(v) != t.Want {
			t.Fatalf("reported %q, expected %s", v, t.Want)
		}
		auth := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:admin"))}
		// UP means the web process is ready; the Compute Engine starts after it, and health stays RED
		// ("Compute Engine is not operational") until it does
		for i := 0; ; i++ {
			c, h := DoH("GET", base+"/api/system/health", "", auth)
			if c == 200 && strings.Contains(h, `"health":"GREEN"`) {
				break
			}
			if i == 40 {
				t.Fatalf("health %d: %s\n%s", c, h, t.Logs(name))
			}
			time.Sleep(3 * time.Second)
		}
		t.Logf("smoke test passed (nonroot user: %s, read-only rootfs, UP, version %s, health GREEN)", t.User("1001"), strings.TrimSpace(v))
	})
}
