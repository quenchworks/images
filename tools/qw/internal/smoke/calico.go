package smoke

func init() {
	register("calico-calico", func(t *T) {
		v := t.RunEntryAny("/usr/bin/calico", "version")
		t.Logf("calico version: %s", v)
		t.WantVersionV(v)
		// one binary behind every component the operator starts from this image
		// (an unknown name prints the general help, so each check needs the component's own words)
		t.Contains(t.RunEntryAny("/usr/bin/calico", "component", "apiserver", "--help"), "run a calico api server", "component apiserver")
		for _, c := range []string{"typha", "kube-controllers", "csi", "flexvol", "key-cert-provisioner", "cni", "goldmane", "guardian"} {
			t.Contains(t.RunEntryAny("/usr/bin/calico", "component", c, "--help"), "calico component "+c, "component "+c)
		}
		t.WantVersionV(t.RunEntryAny("/usr/bin/calicoctl", "version", "--client"))
		out, _ := t.RunFlags([]string{"-e", "CNI_COMMAND=VERSION", "--entrypoint", "/usr/bin/calico"})
		t.Contains(out, `"supportedVersions"`, "CNI VERSION reply")
		t.Contains(t.RunEntryAny("/usr/bin/csi-node-driver-registrar", "--help"), "-csi-address", "registrar usage")
		t.Logf("smoke test passed")
	})
	register("calico-third-party-cni-plugins", func(t *T) {
		for _, b := range []string{"host-local", "loopback", "portmap", "tuning", "flannel"} {
			out, _ := t.RunFlags([]string{"-e", "CNI_COMMAND=VERSION", "--entrypoint", "/plugins/" + b})
			t.Contains(out, `"supportedVersions"`, b+" CNI VERSION reply")
		}
		// the installer copies all five into the shared directory the operator mounts
		out, _ := t.RunFlags([]string{"--tmpfs", "/stage:mode=1777"})
		for _, b := range []string{"host-local", "loopback", "portmap", "tuning", "flannel"} {
			t.Contains(out, "staged "+b+" -> /stage", "installer")
		}
		t.Logf("smoke test passed")
	})
	register("calico-node", func(t *T) {
		v := t.RunEntryAny("/usr/bin/calico", "version")
		t.Logf("%s", v)
		t.WantVersionV(v)
		// BIRD for both families, the BPF objects, the runit services, the host tools and the pinned nft
		t.Logf("%s", t.RunEntry("/bin/bash", "-c", `set -e
for b in calico mountns bird bird6 birdcl birdcl6 start_runit runsvdir svlogd ip tc arp ipset iptables-nft-save iptables-legacy-save modprobe conntrack bpftool nft sysctl; do command -v $b >/dev/null || { echo "missing $b"; exit 1; }; done
bird --version 2>&1; bird6 --version 2>&1
nft --version | grep -F 'v1.1.1 '
n=$(ls /usr/lib/calico/bpf/*.o | wc -l); test "$n" -gt 100; echo "$n BPF objects"
for s in bird bird6 confd felix node-services; do test -x /etc/service/available/$s/run; done
test -d /etc/calico/confd/templates && test -x /etc/rc.local && test -n "$SVDIR"
ls /included-source`))
		// without a cluster the start script must fail at startup, not on a missing file
		out := t.RunAny()
		t.Contains(out, "Calico node failed to start", "start_runit without a datastore")
		t.Logf("smoke test passed")
	})
}
