package smoke

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	// Real relayed packets, with coturn's own client and echo peer in containers of their own. The image's configuration
	// refuses a client without a login and a private peer; an exception for one peer lets the packets through, a wrong
	// password does not, and the user is still in SQLite after the container is replaced. Then a shared secret over TLS.
	register("coturn", func(t *T) {
		u := t.User("1001")
		t.WantVersion(t.RunAny("--version"))
		net, vol := t.Name("net"), t.Name("data")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		ip := func(c string) string {
			return strings.TrimSpace(t.Docker("inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", c))
		}
		peer := t.Name("peer")
		t.Start(peer, []string{"--network", net, "--entrypoint", "/usr/bin/turnutils_peer"}, "-v")
		d := t.TempDir()
		cert, key := certPair("turn")
		os.WriteFile(filepath.Join(d, "tls.crt"), cert, 0o644)
		os.WriteFile(filepath.Join(d, "tls.key"), key, 0o644)
		tls := []string{"-v", d + ":/tls:ro"}

		// client sends 5 packets through the server to the peer and says whether all of them came back
		client := func(srv string, args ...string) (string, bool) {
			out, _ := t.RunAnyFor(25*time.Second, append([]string{"--network", net, "--entrypoint", "/usr/bin/turnutils_uclient"}, tls...),
				append(append([]string{"-v", "-c", "-n", "5", "-e", ip(peer)}, args...), ip(srv))...)
			return out, strings.Contains(out, "tot_recv_msgs=5") && strings.Contains(out, "Total lost packets 0 ")
		}
		server := func(suffix string, args ...string) string {
			n := t.Name(suffix)
			t.Start(n, append([]string{"--network", net, "--read-only", "--cap-drop", "ALL", "--tmpfs", "/tmp", "-v", vol + ":/var/lib/coturn",
				"-p", "127.0.0.1:18125:9641"}, tls...), args...)
			t.WaitLog(n, "Total auth threads", 20)
			return n
		}

		first := server("first")
		for _, b := range []string{"SQLite", "Redis", "PostgreSQL", "MySQL"} {
			t.Match(t.Logs(first), `(?i)`+b+`[^\n]* supported`, "start log")
		}
		t.Docker("exec", first, "turnadmin", "-a", "-b", "/var/lib/coturn/turndb", "-u", "alice", "-r", "localhost", "-p", "Smoke-Pass-1")
		if out, ok := client(first); ok {
			t.Fatalf("a client without a login was served\n%s", out)
		}
		out, ok := client(first, "-u", "alice", "-w", "Smoke-Pass-1")
		if ok {
			t.Fatalf("a private peer was reached with the default configuration\n%s", out)
		}
		t.Contains(out, "403", "answer for a private peer")
		t.Docker("rm", "-f", first)

		conf := []string{"-c", "/etc/coturn/turnserver.conf", "--allowed-peer-ip=" + ip(peer)}
		second := server("second", append(conf, "--prometheus")...)
		if out, ok := client(second, "-u", "alice", "-w", "Smoke-Pass-1"); !ok {
			t.Fatalf("relaying with the stored user failed\n%s\n%s", out, t.Logs(second))
		}
		if out, ok := client(second, "-u", "alice", "-w", "wrong"); ok {
			t.Fatalf("a wrong password was accepted\n%s", out)
		}
		if c, _ := Get("http://127.0.0.1:18125/"); c != 200 {
			t.Fatalf("health check HTTP %d", c)
		}
		_, metrics := Get("http://127.0.0.1:18125/metrics")
		t.Contains(string(metrics), "turn_total_traffic", "metrics")
		t.Docker("rm", "-f", second)

		third := server("third", append(conf, "--use-auth-secret", "--static-auth-secret=Smoke-Secret-1", "--cert=/tls/tls.crt", "--pkey=/tls/tls.key")...)
		if out, ok := client(third, "-t", "-S", "-E", "/tls/tls.crt", "-W", "Smoke-Secret-1", "-u", "bob"); !ok {
			t.Fatalf("relaying over TLS with the shared secret failed\n%s\n%s", out, t.Logs(third))
		}
		if out, ok := client(third, "-t", "-S", "-E", "/tls/tls.crt", "-W", "wrong", "-u", "bob"); ok {
			t.Fatalf("a wrong shared secret was accepted\n%s", out)
		}
		t.Logf("smoke test passed (relayed packets with a stored user and with a shared secret over TLS; no login, wrong login and private peer refused; uid %s)", u)
	})
}
