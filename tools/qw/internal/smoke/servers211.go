package smoke

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	// K8up runs one image for the operator and for its backup pods, which exec restic. As uid 1001 on a
	// read-only rootfs: the stamped version, both subcommands, and a restic init, backup and restore round
	// trip with the restic the image carries (RESTIC_BINARY), the file restored byte for byte.
	register("k8up", func(t *T) {
		t.User("1001")
		if t.Want != "" {
			t.Match(t.Run("--version"), `version=`+strings.ReplaceAll(t.Want, ".", `\.`)+` `, "the stamped version")
		}
		// job pods run /usr/local/bin/k8up, the operator's fixed BACKUP_COMMAND_RESTIC
		t.Match(t.RunEntry("/usr/local/bin/k8up", "--version"), `version=`, "k8up at /usr/local/bin")
		help := t.Run("--help")
		for _, sub := range []string{"operator", "restic"} {
			if !strings.Contains(help, sub) {
				t.Fatalf("k8up --help lists no %s subcommand:\n%s", sub, help)
			}
		}
		rh := t.Run("restic", "--help")
		// the help prints the flag's built-in default; the image sets RESTIC_BINARY, which overrides it
		if !strings.Contains(rh, "[$RESTIC_BINARY]") {
			t.Fatalf("k8up restic no longer reads RESTIC_BINARY:\n%s", rh)
		}
		if env := t.Docker("inspect", t.Image, "--format", "{{range .Config.Env}}{{println .}}{{end}}"); !strings.Contains(env, "RESTIC_BINARY=/usr/bin/restic") {
			t.Fatalf("the image does not point RESTIC_BINARY at its restic:\n%s", env)
		}

		work, err := os.MkdirTemp("", "k8up-")
		if err != nil {
			t.Fatalf("%v", err)
		}
		t.Cleanup(func() { os.RemoveAll(work) })
		os.Chmod(work, 0o755) // MkdirTemp makes it 0700, which uid 1001 cannot enter
		for _, d := range []string{"repo", "restore"} {
			if err := os.MkdirAll(filepath.Join(work, d), 0o777); err != nil {
				t.Fatalf("%v", err)
			}
			os.Chmod(filepath.Join(work, d), 0o777)
		}
		// The source is a file in the image, not on the bind mount: restic opens sources with O_NOATIME,
		// which Docker Desktop's file sharing answers with EIO instead of the EPERM restic falls back on.
		cid := t.Docker("create", t.Image)
		t.Cleanup(func() { docker("rm", "-f", cid) })
		t.Docker("cp", cid+":/etc/os-release", filepath.Join(work, "want"))
		want, err := os.ReadFile(filepath.Join(work, "want"))
		if err != nil || len(want) == 0 {
			t.Fatalf("reading /etc/os-release out of the image: %v", err)
		}
		restic := func(args ...string) string {
			a := []string{"run", "--rm", "--read-only", "--tmpfs", "/tmp", "-v", work + ":/w", "-e", "RESTIC_PASSWORD=pw",
				"--entrypoint", "/usr/bin/restic", t.Image, "-r", "/w/repo"}
			return t.Docker(append(a, args...)...)
		}
		restic("init")
		t.Match(restic("backup", "/etc/os-release"), `snapshot [0-9a-f]+ saved`, "a saved snapshot")
		restic("restore", "latest", "--target", "/w/restore")
		got, err := os.ReadFile(filepath.Join(work, "restore", "etc", "os-release"))
		if err != nil || string(got) != string(want) {
			t.Fatalf("restored file differs: %q (%v), want %q", got, err, want)
		}
		t.Logf("smoke test passed (version, operator and restic subcommands, restic init/backup/restore as uid 1001 on a read-only rootfs)")
	})

	// Spegel's DaemonSet runs `spegel configuration` in an init container to write containerd mirror
	// config, then `spegel registry`, which needs containerd (the chart's kind gate covers it). Here, as
	// uid 1001 on a read-only rootfs: the version from the build info, the subcommands, and the hosts.toml
	// that `configuration` writes for docker.io, with upstream's server and our mirror target.
	register("spegel", func(t *T) {
		t.User("1001")
		if t.Want != "" {
			t.Match(t.Run("version"), `spegel version v`+strings.ReplaceAll(t.Want, ".", `\.`)+` `, "the stamped version")
		}
		help := t.Run("--help")
		for _, sub := range []string{"configuration", "registry", "cleanup"} {
			if !strings.Contains(help, sub) {
				t.Fatalf("spegel --help lists no %s subcommand:\n%s", sub, help)
			}
		}
		work, err := os.MkdirTemp("", "spegel-")
		if err != nil {
			t.Fatalf("%v", err)
		}
		t.Cleanup(func() { os.RemoveAll(work) })
		os.Chmod(work, 0o777) // uid 1001 writes the config here
		t.Docker("run", "--rm", "--read-only", "--user", "1001", "-v", work+":/certs.d", t.Image, "configuration",
			"--containerd-registry-config-path=/certs.d", "--mirrored-registries=https://docker.io",
			"--mirror-targets=http://127.0.0.1:30020")
		got, err := os.ReadFile(filepath.Join(work, "docker.io", "hosts.toml"))
		if err != nil {
			t.Fatalf("spegel configuration wrote no docker.io/hosts.toml: %v", err)
		}
		for _, want := range []string{"server = 'https://registry-1.docker.io'", "[host.'http://127.0.0.1:30020']"} {
			if !strings.Contains(string(got), want) {
				t.Fatalf("hosts.toml lacks %q:\n%s", want, got)
			}
		}
		t.Logf("smoke test passed (version, subcommands, containerd mirror config written as uid 1001 on a read-only rootfs)")
	})

	// Capsule's controller logs its version and then needs a cluster. As uid 1001 on a read-only rootfs:
	// the stamped version, the flags its chart passes, and, with the in-cluster variables set as a pod
	// sees them, that it gets as far as the API server instead of refusing the environment.
	register("capsule", func(t *T) {
		t.User("1001")
		out, _ := docker("run", "--rm", "--read-only", "--user", "1001", "-e", "KUBECONFIG=/nonexistent", t.Image)
		if t.Want != "" {
			t.Match(out, `Capsule Version v`+strings.ReplaceAll(t.Want, ".", `\.`)+` `, "the stamped version")
		}
		help := t.RunAny("--help")
		for _, f := range []string{"--metrics-addr", "--webhook-port", "--configuration-name", "--enable-leader-election"} {
			if !strings.Contains(help, f) {
				t.Fatalf("capsule --help lists no %s:\n%s", f, help)
			}
		}
		pod, _ := docker("run", "--rm", "--read-only", "--user", "1001", "-e", "KUBERNETES_SERVICE_HOST=127.0.0.1",
			"-e", "KUBERNETES_SERVICE_PORT=6443", t.Image)
		if !strings.Contains(pod, "Capsule Version") || strings.Contains(pod, "panic:") {
			t.Fatalf("capsule did not start the way a pod would:\n%s", pod)
		}
		t.Logf("smoke test passed (version, chart flags, in-cluster startup up to the API server, uid 1001 on a read-only rootfs)")
	})

	// node-problem-detector runs as root like upstream (it reads /dev/kmsg on a node). Outside a node it runs the
	// system-stats monitor alone, with the Kubernetes exporter off, and serves host metrics over Prometheus.
	register("node-problem-detector", func(t *T) {
		// /node-problem-detector is the path upstream's image and charts run
		v := t.RunEntry("/node-problem-detector", "--version")
		if t.Want != "" {
			t.Contains(v, "v"+t.Want, "version")
		}
		// the counter configs call log-counter at the path upstream installs it
		if out, _ := docker("run", "--rm", "--entrypoint", "/home/kubernetes/bin/log-counter", t.Image, "--help"); !strings.Contains(out, "journald-source") {
			t.Fatalf("log-counter --help:\n%s", out)
		}
		name := t.Name("")
		t.Start(name, []string{"--read-only", "-p", "20257", "--entrypoint", "/usr/bin/node-problem-detector"},
			"--enable-k8s-exporter=false", "--prometheus-address=0.0.0.0", "--config.system-log-monitor=",
			"--config.system-stats-monitor=/config/system-stats-monitor.json")
		m := t.WaitHTTP("http://127.0.0.1:"+t.hostPort(name, "20257/tcp")+"/metrics", 30, name)
		t.Contains(m, "cpu_load_1m", "/metrics")
		t.Logf("smoke test passed (version, log-counter, system-stats monitor serving host metrics, read-only rootfs)")
	})

	// local-path-provisioner needs a cluster to do anything; outside one it must report its version, list the
	// start command the chart runs, and refuse to start without its config instead of crashing.
	register("local-path-provisioner", func(t *T) {
		if t.Want != "" {
			t.Contains(t.Run("--version"), "v"+t.Want, "version")
		}
		t.Contains(t.Run("start", "--help"), "--helper-image", "start --help")
		out, err := t.TryRun("start", "--provisioner-name", "rancher.io/local-path", "--namespace", "default",
			"--helper-image", "busybox", "--config", "/nonexistent/config.json", "--configmap-name", "x")
		if err == nil {
			t.Fatalf("start with a missing config succeeded:\n%s", out)
		}
		t.Logf("smoke test passed (version, start flags, refuses a missing config; nonroot uid %s)", t.User("1001"))
	})

	// csi-driver-nfs: outside a node it still has to stamp its version, find mount.nfs, and serve CSI on its socket.
	register("csi-driver-nfs", func(t *T) {
		if out, err := docker("run", "--rm", "--entrypoint", "/usr/sbin/mount.nfs", t.Image, "-V"); !strings.Contains(out, "nfs-utils") {
			t.Fatalf("mount.nfs -V: %v\n%s", err, out)
		}
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777"}, "--nodeid=smoke", "--endpoint=unix:///tmp/csi.sock", "-v=2")
		var logs string
		for i := 0; i < 30; i++ {
			if logs = t.Logs(name); strings.Contains(logs, "Listening for connections") {
				break
			}
			time.Sleep(time.Second)
		}
		t.Contains(logs, "Listening for connections", "CSI socket")
		if t.Want != "" {
			t.Contains(logs, "Driver Version: v"+t.Want, "version")
		}
		t.Logf("smoke test passed (version, mount.nfs, CSI socket served on a read-only rootfs)")
	})

	// snapshot-controller only talks to the API server: as uid 1001 on a read-only rootfs it must stamp
	// its version and reach the API step against a dead kubeconfig.
	register("snapshot-controller", func(t *T) {
		u := t.User("1001")
		if t.Want != "" {
			t.Contains(t.Run("--version"), "v"+t.Want, "version")
		}
		flags := []string{"--read-only", "-v", t.DeadKubeconfig() + ":/w/kubeconfig:ro"}
		out, _ := t.RunAnyFor(60*time.Second, flags, "--kubeconfig=/w/kubeconfig", "--v=2")
		t.Contains(out, "127.0.0.1:1", "reached the API server step")
		t.Logf("smoke test passed (snapshot-controller %s dials the API server; nonroot user %s)", t.Want, u)
	})

	// csi-driver-smb: outside a node it still has to stamp its version, find mount.cifs, and serve CSI on its socket.
	// mount.cifs sets its capabilities before it does anything, -V included, so that check runs privileged as in the chart.
	register("csi-driver-smb", func(t *T) {
		if out, err := docker("run", "--rm", "--privileged", "--entrypoint", "/usr/sbin/mount.cifs", t.Image, "-V"); !strings.Contains(out, "mount.cifs version") {
			t.Fatalf("mount.cifs -V: %v\n%s", err, out)
		}
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777"}, "--nodeid=smoke", "--endpoint=unix:///tmp/csi.sock", "-v=2")
		var logs string
		for i := 0; i < 30; i++ {
			if logs = t.Logs(name); strings.Contains(logs, "Listening for connections") {
				break
			}
			time.Sleep(time.Second)
		}
		t.Contains(logs, "Listening for connections", "CSI socket")
		if t.Want != "" {
			t.Contains(logs, "Driver Version: v"+t.Want, "version")
		}
		t.Logf("smoke test passed (version, mount.cifs, CSI socket served on a read-only rootfs)")
	})

	// samba: refuses to start without SMB_PASSWORD, then on a read-only rootfs serves /share to the smb
	// account (a write lands as uid 1001) and turns a wrong password away.
	register("samba", func(t *T) {
		if out, _ := docker("run", "--rm", t.Image); !strings.Contains(out, "set SMB_PASSWORD") {
			t.Fatalf("no SMB_PASSWORD: want a refusal, got\n%s", out)
		}
		name := t.Name("")
		tmp := []string{"--read-only", "-e", "SMB_PASSWORD=smoke-pass"}
		for _, d := range []string{"/run/samba", "/var/lib/samba", "/var/cache/samba", "/var/log/samba", "/share", "/tmp"} {
			tmp = append(tmp, "--tmpfs", d)
		}
		t.Start(name, tmp)
		var logs string
		for i := 0; i < 30; i++ {
			if logs = t.Logs(name); strings.Contains(logs, "started.") {
				break
			}
			time.Sleep(time.Second)
		}
		if t.Want != "" {
			t.Contains(logs, "smbd version "+t.Want+" started", "version")
		}
		var out string
		var err error
		for i := 0; i < 15; i++ {
			if out, err = docker("exec", name, "smbclient", "//127.0.0.1/share", "-U", "smb%smoke-pass", "-c", "mkdir proof; ls"); err == nil && strings.Contains(out, "proof") && !strings.Contains(out, "NT_STATUS") {
				break
			}
			time.Sleep(time.Second)
		}
		if err != nil || strings.Contains(out, "NT_STATUS") {
			t.Fatalf("authenticated write: %v\n%s", err, out)
		}
		if own, _ := docker("exec", name, "stat", "-c", "%u", "/share/proof"); own != "1001" {
			t.Fatalf("/share/proof owned by %q, want 1001", own)
		}
		if out, _ := docker("exec", name, "smbclient", "//127.0.0.1/share", "-U", "smb%wrong", "-c", "ls"); !strings.Contains(out, "NT_STATUS_LOGON_FAILURE") {
			t.Fatalf("wrong password not refused:\n%s", out)
		}
		t.Logf("smoke test passed (refuses without a password, authenticated write as uid 1001 on a read-only rootfs, wrong password refused)")
	})

	// volsync: every mover tool the operator's Jobs call is present and runs, and the manager stamps its
	// version and reaches the API server step. The entrypoint is bash, as upstream's, so commands go through -c.
	register("volsync", func(t *T) {
		u := t.User("1001")
		out := t.Run("-c", "rclone version && restic version && syncthing --version && diskrsync --help 2>&1 | head -1 && "+
			"rsync --version | head -1 && command -v rrsync munge-symlinks stunnel sshd ssh-keygen setfacl find python3 && "+
			"test -x /diskrsync-tcp && test -x /mover-restic/entry.sh && test -r /mover-syncthing/config-template.xml && echo tools-ok && "+
			// the rsync-tls server's own cipher line must load: OpenSSL 4 refuses kPSK
			"cd /tmp && echo volsync:00112233445566778899aabbccddeeff > psk.txt && "+
			"printf 'foreground = no\\npid = /tmp/st.pid\\n[rsync]\\n%s\\nPSKsecrets = /tmp/psk.txt\\nsslVersionMin = TLSv1.3\\naccept = 8000\\nconnect = 8873\\n' "+
			"\"$(grep -m1 '^ciphers' /mover-rsync-tls/server.sh)\" > st.conf && stunnel st.conf && echo stunnel-ok")
		for _, w := range []string{"rclone v1.76.1", "restic ", "v1.30.0", "rsync  version", "tools-ok", "stunnel-ok"} {
			t.Contains(out, w, w)
		}
		flags := []string{"--read-only", "-v", t.DeadKubeconfig() + ":/w/kubeconfig:ro"}
		logs, _ := t.RunAnyFor(60*time.Second, flags, "-c", "/manager --kubeconfig=/w/kubeconfig --health-probe-bind-address=:8081")
		if t.Want != "" {
			t.Contains(logs, "Operator Version: v"+t.Want, "version")
		}
		t.Contains(logs, "127.0.0.1:1", "reached the API server step")
		t.Logf("smoke test passed (movers rclone, restic, syncthing, diskrsync, rsync+rrsync, stunnel, sshd; manager %s dials the API server; nonroot user %s)", t.Want, u)
	})
}
