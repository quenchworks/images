package smoke

import (
	"io"
	"net/http"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs with /data on a volume: the editor serves, a flow deployed through the admin
	// API answers on its own HTTP endpoint, and after a restart the flow (saved to /data) still answers.
	register("node-red", func(t *T) {
		const base = "http://127.0.0.1:11880"
		u := t.User("1001")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/data", "-p", "127.0.0.1:11880:1880"}
		name := t.Name("")
		t.Start(name, flags)
		t.Contains(t.WaitHTTP(base+"/", 90, name), "Node-RED", "the editor")
		c := &http.Client{Timeout: 30 * time.Second}
		r, err := c.Get(base + "/settings")
		if err != nil {
			t.Fatalf("GET /settings: %v", err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		t.Contains(string(b), `"version":"`+t.Want+`"`, "the runtime version")
		const flows = `[{"id":"t1","type":"tab","label":"smoke"},
{"id":"in1","type":"http in","z":"t1","url":"/quench","method":"get","wires":[["fn1"]]},
{"id":"fn1","type":"change","z":"t1","rules":[{"t":"set","p":"payload","pt":"msg","to":"quench-smoke-ok","tot":"str"}],"wires":[["out1"]]},
{"id":"out1","type":"http response","z":"t1","statusCode":"200","wires":[]}]`
		req, _ := http.NewRequest("POST", base+"/flows", strings.NewReader(flows))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Node-RED-Deployment-Type", "full")
		r, err = c.Do(req)
		if err != nil || r.StatusCode != 200 && r.StatusCode != 204 {
			t.Fatalf("deploying the flow failed: %v %v", err, r)
		}
		r.Body.Close()
		t.Contains(t.WaitHTTP(base+"/quench", 30, name), "quench-smoke-ok", "the deployed flow's endpoint")
		docker("rm", "-f", name)
		again := t.Name("again")
		t.Start(again, flags)
		t.Contains(t.WaitHTTP(base+"/quench", 90, again), "quench-smoke-ok", "the flow after a restart")
		t.Logf("smoke test passed (node-red %s: read-only boot, flow deployed over the admin API answers on /quench and survives a restart from /data; user %s)", t.Want, u)
	})
}
