package smoke

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	// The daemon in host-policy mode, no cluster: it must load its BPF system monitor and bring up an
	// enforcer for whichever LSM the kernel runs (BPF-LSM here, AppArmor on Ubuntu runners).
	register("kubearmor", func(t *T) {
		name := t.Name("")
		t.Start(name, []string{"--privileged", "--pid", "host",
			"-v", "/sys/fs/bpf:/sys/fs/bpf", "-v", "/sys/kernel/security:/sys/kernel/security",
			"-v", "/sys/kernel/debug:/sys/kernel/debug"},
			"-k8s=false", "-enableKubeArmorPolicy=false", "-enableKubeArmorHostPolicy=true",
			"-hostVisibility=process,file,network,capabilities")
		var logs string
		for i := 0; ; i++ {
			logs = t.Logs(name)
			if strings.Contains(logs, "Initialized KubeArmor Enforcer") || strings.Contains(logs, "Disabled KubeArmor Enforcer") {
				break
			}
			if i == 60 {
				t.Fatalf("daemon never reached its enforcer:\n%s", logs)
			}
			time.Sleep(time.Second)
		}
		t.Contains(logs, "Initialized KubeArmor Monitor", "BPF system monitor loaded")
		t.Contains(logs, "Initialized KubeArmor Enforcer", "an LSM enforcer")
		if t.Want != "" {
			t.Contains(logs, "version: v"+t.Want, "build info")
		}
		t.Logf("smoke test passed (kubearmor %s: host mode, BPF system monitor and LSM enforcer up)", t.Want)
	})

	// The init container's real job: dump this host's BTF to vmlinux.h and compile system_monitor.bpf.o
	// into the /opt/kubearmor/BPF mount, as it does on every node before the daemon starts.
	register("kubearmor-init", func(t *T) {
		out := t.TempDir()
		os.Chmod(out, 0o777)
		log, err := t.RunFlags([]string{"-v", "/sys/kernel/btf:/sys/kernel/btf:ro", "-v", out + ":/opt/kubearmor/BPF"})
		if err != nil {
			t.Fatalf("compile.sh failed: %v\n%s", err, log)
		}
		t.Contains(log, "Compiling eBPF bytecode", "BPF/Makefile ran")
		fi, err := os.Stat(filepath.Join(out, "system_monitor.bpf.o"))
		if err != nil || fi.Size() == 0 {
			t.Fatalf("no system_monitor.bpf.o in the BPF mount:\n%s", log)
		}
		t.Logf("smoke test passed (kubearmor-init %s: node BTF to vmlinux.h, system_monitor.bpf.o %d bytes in the hostPath)", t.Want, fi.Size())
	})
}
