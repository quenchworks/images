package smoke

import (
	"strings"
	"time"
)

func init() {
	// Privileged with host PID and BTF (as the chart's DaemonSet runs it): tracee loads its BPF object and
	// reports a sched_process_exec event for a marker process started in another container.
	register("tracee", func(t *T) {
		v := t.RunAny("version")
		t.Contains(v, "v"+t.Want, "tracee version")
		name := t.Name("")
		mark := t.Name("mark")
		t.Start(name, []string{"--privileged", "--pid=host", "--user", "0", "-v", "/etc/os-release:/etc/os-release-host:ro",
			"-v", "/sys/kernel/security:/sys/kernel/security:ro", "--tmpfs", "/tmp"},
			"--events", "sched_process_exec", "--output", "json")
		// wait until the probes are attached: the first event in the log
		t.waitFor(90, 2*time.Second, name, "tracee never emitted an event", func() bool {
			if s := t.Docker("inspect", "-f", "{{.State.Status}}", name); s != "running" {
				t.Fatalf("tracee died during startup\n%s", t.Logs(name))
			}
			return strings.Contains(t.Logs(name), `"eventName":"sched_process_exec"`)
		})
		docker("run", "--rm", "--entrypoint", "/tracee/tracee", t.Image, "version", "--"+mark)
		t.waitFor(30, time.Second, name, "no sched_process_exec event for the marker process", func() bool {
			return strings.Contains(t.Logs(name), mark)
		})
		t.Logf("smoke test passed (tracee %s: BPF object loaded, an exec in another container traced)", t.Want)
	})
}
