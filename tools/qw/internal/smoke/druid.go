package smoke

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	// A coordinator (also the overlord, hosting Derby) on a read-only root beside ZooKeeper, configured through a
	// runtime.properties in /etc/druid/role: health, the version, the coordinator and overlord leaders.
	register("druid", func(t *T) {
		t.User("1001")
		const zkImg = "ghcr.io/quenchworks/images/zookeeper:3.9.7"
		net_ := t.Name("net")
		t.Docker("network", "create", net_)
		t.Cleanup(func() { docker("network", "rm", net_) })
		zk := t.Name("zk")
		t.Docker("run", "-d", "--name", zk, "--network", net_, zkImg)
		t.Cleanup(func() { docker("rm", "-f", zk) })
		app := t.Name("")
		role := t.TempDir()
		props := strings.Join([]string{
			"druid.service=druid/coordinator",
			"druid.host=" + app,
			"druid.plaintextPort=8081",
			"druid.zk.service.host=" + zk,
			"druid.coordinator.asOverlord.enabled=true",
			"druid.coordinator.asOverlord.overlordService=druid/overlord",
			"druid.coordinator.startDelay=PT5S",
			"druid.coordinator.period=PT10S",
			"druid.indexer.queue.startDelay=PT5S",
			"druid.indexer.storage.type=metadata",
		}, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(role, "runtime.properties"), []byte(props), 0o644); err != nil {
			t.Fatalf("runtime.properties: %v", err)
		}
		t.Start(app, []string{"--network", net_, "--read-only", "--tmpfs", "/tmp:exec",
			"--tmpfs", "/var/lib/druid:uid=1001,gid=1001", "-v", role + ":/etc/druid/role:ro",
			"-p", "127.0.0.1:18081:8081"}, "coordinator")
		const base = "http://127.0.0.1:18081"
		t.waitFor(180, time.Second, app, "/status/health never answered true", func() bool {
			c, b := Get(base + "/status/health")
			return c == 200 && strings.TrimSpace(b) == "true"
		})
		if c, b := Get(base + "/status"); c != 200 || (t.Want != "" && !strings.Contains(b, `"version":"`+t.Want+`"`)) {
			t.Fatalf("/status: %d %s (want version %s)", c, b, t.Want)
		}
		t.waitFor(60, time.Second, app, "no coordinator or overlord leader", func() bool {
			c1, l1 := Get(base + "/druid/coordinator/v1/leader")
			c2, l2 := Get(base + "/druid/indexer/v1/leader")
			return c1 == 200 && c2 == 200 && strings.Contains(l1, app) && strings.Contains(l2, app)
		})
	})
}
