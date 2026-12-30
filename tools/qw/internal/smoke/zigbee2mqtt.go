package smoke

import (
	"strings"
	"time"
)

// zigbeeRadio plays a Zigbee stick with OpenThread RCP firmware on TCP port 6638: it answers what the driver asks when it
// starts and accepts every setting. No devices. Run with the image's own node.
const zigbeeRadio = `
const {encodeSpinelFrame, decodeSpinelFrame} = require("/app/node_modules/zigbee-on-host/dist/spinel/spinel.js");
const values = {1: [4, 3], 2: [...Buffer.from("QUENCH-RCP/1.0; SIM; Jan 1 2026\0")], 3: [3], 36: [181], 37: [5], 38: [160], 39: [156]};
require("node:net").createServer((s) => {
  let buf = Buffer.alloc(0);
  s.on("error", () => {});
  s.on("data", (d) => {
    buf = Buffer.concat([buf, d]);
    for (;;) {
      while (buf[0] === 126 && buf[1] === 126) buf = buf.subarray(1);
      const end = buf.indexOf(126, 1);
      if (end < 0) return;
      const f = decodeSpinelFrame(buf.subarray(0, end + 1));
      buf = buf.subarray(end + 1);
      const send = (tid, p) => s.write(encodeSpinelFrame({header: {tid, nli: 0, flg: 2}, commandId: 6, payload: Buffer.from(p)}));
      if (f.commandId === 1) { send(0, [0, 114]); continue; }
      if (f.commandId === 3) {
        if (f.payload[0] === 113) send(f.header.tid, [0, 0]); else send(f.header.tid, f.payload);
        continue;
      }
      // the two API version numbers have a two-byte property id
      const id = f.payload[0] & 128 ? (f.payload[0] & 127) | (f.payload[1] << 7) : f.payload[0];
      const v = id === 176 ? [10] : id === 177 ? [4] : values[id] ?? [0];
      send(f.header.tid, [...f.payload, ...v]);
    }
  });
}).listen(6638, () => console.log("radio ready"));
`

func init() {
	register("zigbee2mqtt", func(t *T) {
		u := t.User("1001")
		const token = "Quench-CI-Zigbee-2026"
		net, mq, radio, vol := t.Name("net"), t.Name("mq"), t.Name("radio"), t.Name("data")
		t.Docker("network", "create", net)
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol); docker("network", "rm", net) })
		t.Docker("run", "-d", "--name", mq, "--network", net, "ghcr.io/quenchworks/images/mosquitto:2.1.4")
		t.Docker("run", "-d", "--name", radio, "--network", net, "--entrypoint", "/usr/bin/node", t.Image, "-e", zigbeeRadio)
		t.Cleanup(func() { docker("rm", "-f", mq, radio) })
		t.WaitLog(radio, "radio ready", 30)

		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/app/data",
			"-e", "ZIGBEE2MQTT_CONFIG_MQTT_SERVER=mqtt://" + mq + ":1883",
			"-e", "ZIGBEE2MQTT_CONFIG_SERIAL_PORT=tcp://" + radio + ":6638",
			"-e", "ZIGBEE2MQTT_CONFIG_SERIAL_ADAPTER=zoh",
			"-e", "ZIGBEE2MQTT_CONFIG_FRONTEND_ENABLED=true",
			"-e", "ZIGBEE2MQTT_CONFIG_FRONTEND_AUTH_TOKEN=" + token}
		topic := func(name string) string {
			out, _ := docker("run", "--rm", "--network", net, "--entrypoint", "mosquitto_sub", "ghcr.io/quenchworks/images/mosquitto:2.1.4",
				"-h", mq, "-t", "zigbee2mqtt/"+name, "-C", "1", "-W", "5")
			return out
		}
		read := func(file string) string {
			return t.Docker("run", "--rm", "-v", vol+":/app/data", "--entrypoint", "/usr/bin/node", t.Image,
				"-e", `process.stdout.write(require("node:fs").readFileSync("/app/data/`+file+`","utf8"))`)
		}
		// what the web page does: open the socket and wait for the first message
		socket := func(server, query string) string {
			out, _ := docker("run", "--rm", "--network", net, "--entrypoint", "/usr/bin/node", t.Image, "-e",
				`const w=new WebSocket("ws://`+server+`:8080/api`+query+`");let n="none";w.onmessage=(e)=>{console.log("got "+String(e.data).slice(0,60));process.exit()};`+
					`w.onclose=(e)=>{console.log("closed "+e.code);process.exit()};setTimeout(()=>{console.log(n);process.exit()},8000)`)
			return out
		}
		up := func(name string) {
			t.Start(name, flags)
			t.waitFor(60, time.Second, name, "never online on MQTT", func() bool { return strings.Contains(topic("bridge/state"), "online") })
		}

		one := t.Name("")
		up(one)
		info := topic("bridge/info")
		t.Contains(info, `"version":"`+t.Want+`"`, "version on MQTT")
		t.Contains(info, "QUENCH-RCP", "the radio's firmware on MQTT")
		page, _ := docker("run", "--rm", "--network", net, "--entrypoint", "/usr/bin/node", t.Image, "-e",
			`fetch("http://`+one+`:8080/").then(async r=>console.log(r.status,await r.text()))`)
		t.Contains(page, "200 ", "web page")
		t.Contains(page, "<script", "web page")
		for _, q := range []string{"", "?token=wrong"} {
			if out := socket(one, q); strings.Contains(out, "got ") {
				t.Fatalf("the web page's API answers without the token (%q): %s", q, out)
			}
		}
		t.Contains(socket(one, "?token="+token), "got ", "the web page's API with the token")

		conf := read("configuration.yaml")
		if strings.Contains(conf, "GENERATE") || !strings.Contains(conf, "network_key:") {
			t.Fatalf("no network key of its own:\n%s", conf)
		}
		if strings.Contains(strings.Join(strings.Fields(conf), ""), "network_key:-1-3-5-7-9") {
			t.Fatalf("the network key is upstream's public default")
		}
		docker("stop", "-t", "20", one)
		docker("rm", "-f", one)
		again := t.Name("again")
		up(again)
		if read("configuration.yaml") != conf {
			t.Fatalf("a restart changed the configuration")
		}
		if l := t.Logs(again); !strings.Contains(l, "resumed") {
			t.Fatalf("the network was not resumed after a restart\n%s", l)
		}
		docker("rm", "-f", again)

		// without any setting: no setup page for the first visitor
		bare := t.Name("bare")
		t.Start(bare, []string{"--network", net, "-e", "Z2M_WATCHDOG=5"})
		time.Sleep(8 * time.Second)
		out, _ := docker("run", "--rm", "--network", net, "--entrypoint", "/usr/bin/node", t.Image, "-e",
			`fetch("http://`+bare+`:8080/").then(r=>console.log("OPEN",r.status),()=>console.log("shut"))`)
		t.Contains(out, "shut", "the setup page is open")

		// the USB part: the compiled module lists ports instead of failing to load
		list := t.RunEntryAny("/usr/bin/node", "-e",
			`require("/app/node_modules/zigbee-herdsman/node_modules/@serialport/bindings-cpp")`)
		if strings.Contains(list, "No native build") || strings.Contains(list, "ERR_DLOPEN") {
			t.Fatalf("serial module: %s", list)
		}
		t.Logf("smoke test passed (user %s: formed a network on a simulated radio, MQTT, token, own keys kept over a restart)", u)
	})
}
