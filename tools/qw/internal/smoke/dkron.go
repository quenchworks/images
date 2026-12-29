package smoke

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func init() {
	// Three servers on read-only rootfs form a cluster and choose a leader, the web UI and all nine plugins are there, a
	// shell job runs by its schedule and its output is kept. When the leader dies the others choose a new one, the
	// schedule goes on, and the dead server comes back with its data.
	register("dkron", func(t *T) {
		u := t.User("1001")
		t.Contains(t.RunAny("version"), t.Want, "dkron version")
		network := t.Name("net")
		t.Docker("network", "create", network)
		t.Cleanup(func() { docker("network", "rm", network) })
		var names []string
		var flags [][]string
		url := func(i int) string { return fmt.Sprintf("http://127.0.0.1:%d", 18091+i) }
		args := []string{"agent", "--server", "--bootstrap-expect=3", "--retry-interval=2s", "--log-level=info"}
		for i := range 3 {
			names = append(names, t.Name(fmt.Sprintf("s%d", i)))
			args = append(args, "--retry-join="+names[i])
			vol := t.Name(fmt.Sprintf("v%d", i))
			t.Docker("volume", "create", vol)
			t.Cleanup(func() { docker("volume", "rm", vol) })
			flags = append(flags, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", network, "--hostname", names[i],
				"-v", vol + ":/var/lib/dkron", "-p", fmt.Sprintf("127.0.0.1:%d:8080", 18091+i)})
		}
		for i := range 3 {
			t.Start(names[i], flags[i], args...)
		}
		call := func(i int, method, path, body string) (int, string) {
			req, _ := http.NewRequest(method, url(i)+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			return insecureDo(req)
		}
		leader := func(i int) string {
			c, b := call(i, "GET", "/v1/leader", "")
			var m struct{ Name string }
			if c != 200 || json.Unmarshal([]byte(b), &m) != nil {
				return ""
			}
			return m.Name
		}
		for i := range 3 {
			t.waitFor(90, time.Second, names[i], "no leader", func() bool { return leader(i) != "" })
		}
		c, page := call(0, "GET", "/ui/", "")
		js := t.Match(page, `assets/index-[0-9a-f]+\.js`, "the web UI's script")
		if sc, b := call(0, "GET", "/ui/"+js, ""); c != 200 || sc != 200 || len(b) < 1<<20 {
			t.Fatalf("the web UI: page %d, script %d with %d bytes", c, sc, len(b))
		}
		if c, b := call(0, "GET", "/health", ""); c != 200 {
			t.Fatalf("a plugin does not run: %d %s", c, b)
		}
		t.Contains(t.Docker("exec", names[0], "ps", "-o", "args"), "dkron-executor-kafka", "plugins are not running")

		if c, b := call(0, "POST", "/v1/jobs", `{"name":"tick","schedule":"@every 3s","timezone":"Asia/Amman","executor":"shell",
			"executor_config":{"shell":"true","command":"echo '{\"a\":41}' | jq -r '\"quench-\" + (.a + 1 | tostring)'"}}`); c != 201 {
			t.Fatalf("create a job: %d %s", c, b)
		}
		type job struct {
			OK int `json:"success_count"`
		}
		count := func(i int) int {
			_, b := call(i, "GET", "/v1/jobs/tick", "")
			var j job
			_ = json.Unmarshal([]byte(b), &j)
			return j.OK
		}
		t.waitFor(60, time.Second, names[0], "the schedule started nothing", func() bool { return count(0) >= 2 })
		if _, b := call(1, "GET", "/v1/jobs/tick/executions", ""); !strings.Contains(b, "quench-42") {
			t.Fatalf("the output of the job is not there: %s", b)
		}

		old := leader(0)
		dead := -1
		for i, n := range names {
			if n == old {
				dead = i
			}
		}
		if dead < 0 {
			t.Fatalf("the leader %q is none of ours", old)
		}
		live := (dead + 1) % 3
		t.Docker("kill", names[dead])
		t.waitFor(60, time.Second, names[live], "no new leader", func() bool { l := leader(live); return l != "" && l != old })
		before := count(live)
		t.waitFor(60, time.Second, names[live], "the schedule stopped with the old leader", func() bool { return count(live) >= before+2 })
		t.Docker("start", names[dead])
		t.waitFor(90, time.Second, names[dead], "the dead server did not come back with the job", func() bool { return count(dead) >= before+2 })

		// A server crashes and is back at a new address while the others still think that the old one lives
		// (gossip-name-conflict.patch). They are paused meanwhile, so that they cannot notice; the placeholder takes the
		// old address.
		for i := range 3 {
			other, third := (i+1)%3, (i+2)%3
			t.Docker("pause", names[other], names[third])
			docker("rm", "-f", names[i])
			t.Docker("run", "-d", "--name", names[i]+"-ip", "--network", network, "--entrypoint", "sleep", t.Image, "600")
			t.Cleanup(func() { docker("rm", "-f", names[i]+"-ip") })
			t.Start(names[i], flags[i], args...)
			time.Sleep(2 * time.Second) // it is joining now
			t.Docker("unpause", names[other], names[third])
			t.waitFor(150, time.Second, names[i], "a server that crashed did not find the cluster again", func() bool { l := leader(i); return l != "" && l == leader(other) })
			before = count(i)
			t.waitFor(60, time.Second, names[i], "a server that crashed gets no new results", func() bool { return count(i) >= before+2 })
		}

		// Everything stops and comes back in another order, so each server gets an address that another one had. The
		// leader must not remove itself (raft-own-address.patch), and the runs must still be recorded.
		for _, order := range [][]int{{2, 0, 1}, {1, 2, 0}, {0, 2, 1}} {
			docker(append([]string{"rm", "-f"}, names...)...)
			for _, i := range order {
				t.Start(names[i], flags[i], args...)
			}
			for i := range 3 {
				t.waitFor(60, time.Second, names[i], "no leader after a full restart", func() bool { l := leader(i); return l != "" && l == leader(0) })
			}
			before = count(1)
			t.waitFor(60, time.Second, names[1], "runs are not recorded after a full restart", func() bool { return count(1) >= before+3 })
		}
		t.Logf("smoke test passed (dkron %s: three servers, web UI, plugins, a scheduled shell job with its output, a killed leader replaced and back with its data, crashed servers back at new addresses, three full restarts with swapped addresses; user %s)", t.Want, u)
	})
}
