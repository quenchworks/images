package smoke

import (
	"os"
	"strings"
	"time"
)

// registryStub is a registry with one image (team/app:1.0) and the receiver of a webhook. GET /flip gives the tag a new
// digest. It logs "hook <body>" and "manifest <reference> <digest>". Run with our node image.
const registryStub = `
const {createHash} = require("node:crypto");
const sha = (s) => "sha256:" + createHash("sha256").update(s).digest("hex");
let n = 1;
const image = () => {
  const config = JSON.stringify({architecture: process.arch === "arm64" ? "arm64" : "amd64", os: "linux", created: "2026-01-0" + n + "T00:00:00Z", config: {Labels: {n: String(n)}}, rootfs: {type: "layers", diff_ids: []}});
  const manifest = JSON.stringify({schemaVersion: 2, mediaType: "application/vnd.oci.image.manifest.v1+json", config: {mediaType: "application/vnd.oci.image.config.v1+json", digest: sha(config), size: config.length}, layers: []});
  return {config, manifest};
};
require("node:http").createServer((q, r) => {
  const {config, manifest} = image(), u = q.url;
  if (u === "/hook") { let b = ""; q.on("data", (d) => b += d).on("end", () => { console.log("hook " + b.replace(/\s+/g, " ")); r.end(); }); return; }
  if (u === "/flip") { n++; r.end("ok"); return; }
  if (u === "/v2/") { r.end("{}"); return; }
  if (u.startsWith("/v2/team/app/tags/list")) { r.setHeader("content-type", "application/json"); r.end('{"name":"team/app","tags":["1.0"]}'); return; }
  if (u.startsWith("/v2/team/app/manifests/")) {
    r.writeHead(200, {"content-type": "application/vnd.oci.image.manifest.v1+json", "docker-content-digest": sha(manifest), "content-length": manifest.length});
    console.log("manifest " + u.split("/").pop() + " " + sha(manifest)); r.end(q.method === "HEAD" ? undefined : manifest); return;
  }
  if (u === "/v2/team/app/blobs/" + sha(config)) { r.end(config); return; }
  r.statusCode = 404; r.end("{}");
}).listen(5000, () => console.log("registry ready"));
`

func init() {
	register("diun", func(t *T) {
		u := t.User("1001")
		const node = "ghcr.io/quenchworks/images/node:26.15.1"
		t.WantVersion(t.Run("--version"))
		net, reg, vol, name := t.Name("net"), t.Name("reg"), t.Name("data"), t.Name("")
		t.Docker("network", "create", net)
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol); docker("network", "rm", net) })
		t.Docker("run", "-d", "--name", reg, "--network", net, "--entrypoint", "/usr/bin/node", node, "-e", registryStub)
		t.Cleanup(func() { docker("rm", "-f", reg) })
		t.WaitLog(reg, "registry ready", 30)

		dir := t.TempDir()
		os.WriteFile(dir+"/images.yml", []byte("- name: "+reg+":5000/team/app:1.0\n  regopt: stub\n"), 0o644)
		up := func() {
			t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/data", "-v", dir + ":/lists:ro",
				"-e", "DIUN_WATCH_SCHEDULE=@every 5s", "-e", "DIUN_WATCH_JITTER=0",
				"-e", "DIUN_REGOPTS_0_NAME=stub", "-e", "DIUN_REGOPTS_0_INSECURETLS=true",
				"-e", "DIUN_PROVIDERS_FILE_FILENAME=/lists/images.yml",
				"-e", "DIUN_NOTIF_WEBHOOK_ENDPOINT=http://" + reg + ":5000/hook", "-e", "DIUN_NOTIF_WEBHOOK_METHOD=POST"})
		}
		log := func(what string) int { out, _ := docker("logs", reg); return strings.Count(out, what) }
		checks := func(n int) {
			from := log("manifest ")
			t.waitFor(60, time.Second, name, "the registry was not asked", func() bool { return log("manifest ") >= from+n })
		}
		flip := func() { t.Docker("exec", reg, "/usr/bin/node", "-e", `fetch("http://127.0.0.1:5000/flip")`) }

		up()
		checks(2)
		if n := log("hook "); n != 0 {
			t.Fatalf("%d messages about an image that did not change\n%s", n, t.Logs(name))
		}
		flip()
		t.waitFor(40, time.Second, name, "no message about the new version", func() bool { return log("hook ") > 0 })
		out, _ := docker("logs", reg)
		t.Contains(out, `"status":"update"`, "webhook")
		t.Contains(out, `/team/app:1.0"`, "webhook")
		if out, err := docker("exec", name, "/usr/bin/diun", "healthcheck"); err != nil {
			t.Fatalf("healthcheck: %s", out)
		}
		if out, _ := docker("run", "--rm", "--network", net, "--entrypoint", "/usr/bin/diun", t.Image, "healthcheck", "--grpc-authority", name+":42286"); !strings.Contains(out, "unhealthy") && !strings.Contains(out, "refused") {
			t.Fatalf("the gRPC port answers from outside: %s", out)
		}

		// the same finding is reported once, also after a restart
		docker("rm", "-f", name)
		up()
		checks(3)
		if n := log("hook "); n != 1 {
			t.Fatalf("%d messages about one new version\n%s", n, t.Logs(name))
		}
		t.Logf("smoke test passed (user %s: a changed tag is reported to a webhook once, the state survives a restart, gRPC closed)", u)
	})
}
