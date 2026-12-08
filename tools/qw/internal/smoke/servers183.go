package smoke

import (
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

func init() {
	// Against our MongoDB, read-only root, nonroot: core migrates and creates the init admin, /version reports the
	// tag, the UI index is served, the admin signs in for a JWT (a wrong password is refused) and an authorized
	// read call answers; deno and git are on the image for Actions and repos.
	register("komodo-core", func(t *T) {
		const base = "http://127.0.0.1:18184"
		const pw = "Smoke-Komodo-2026!"
		u := t.User("1001")
		mongo := envOr("MONGO_IMAGE", "ghcr.io/quenchworks/images/mongodb:8.0.38")
		net, db := t.Name("net"), t.Name("db")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", "--read-only",
			"--tmpfs", "/data:rw,mode=1777,exec", mongo)
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Contains(t.RunEntry("/usr/bin/deno", "--version"), "deno ", "deno --version")
		t.Contains(t.RunEntry("/usr/bin/git", "--version"), "git version", "git --version")
		name := t.Name("")
		t.Start(name, []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777",
			"--tmpfs", "/config/keys:rw,uid=1001,gid=1001", "--tmpfs", "/syncs:rw,uid=1001,gid=1001",
			"--tmpfs", "/repo-cache:rw,uid=1001,gid=1001", "--tmpfs", "/action-cache:rw,uid=1001,gid=1001",
			"-p", "127.0.0.1:18184:9120", "-e", "KOMODO_DATABASE_URI=mongodb://db:27017", "-e", "KOMODO_HOST=" + base,
			"-e", "KOMODO_LOCAL_AUTH=true", "-e", "KOMODO_INIT_ADMIN_USERNAME=admin", "-e", "KOMODO_INIT_ADMIN_PASSWORD=" + pw,
			"-e", "KOMODO_JWT_SECRET=smoke-komodo-jwt-secret-0123456789abcdef"})
		t.waitFor(120, 2*time.Second, name, "core never answered /version", func() bool {
			if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
				t.Fatalf("core exited\n%s", t.Logs(name))
			}
			c, body := Get(base + "/version")
			return c == 200 && strings.TrimSpace(body) == t.Want
		})
		if c, body := Get(base + "/"); c != 200 || !strings.Contains(body, "<div id=\"root\"") {
			t.Fatalf("UI index: %d %.300s", c, body)
		}
		login := func(p string) (int, string) {
			return Post(base+"/auth/login/LoginLocalUser", "application/json", `{"username":"admin","password":"`+p+`"}`)
		}
		if c, _ := login("wrong-password-1"); c == 200 {
			t.Fatalf("a wrong password signed in")
		}
		var jwt string
		t.waitFor(30, 2*time.Second, name, "the init admin never signed in", func() bool {
			c, body := login(pw)
			// JwtOrTwoFactor: {"type":"Jwt","data":{"jwt":"..."}}
			var r struct {
				Type string
				Data struct{ Jwt string }
			}
			if c != 200 || json.Unmarshal([]byte(body), &r) != nil || r.Type != "Jwt" || r.Data.Jwt == "" {
				t.Logf("login answered %d %.200s", c, body)
				return false
			}
			jwt = r.Data.Jwt
			return true
		})
		req, _ := http.NewRequest("POST", base+"/read/GetVersion", strings.NewReader("{}"))
		req.Header.Set("content-type", "application/json")
		req.Header.Set("authorization", jwt)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GetVersion: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(b), t.Want) {
			t.Fatalf("GetVersion with the JWT: %d %.300s", resp.StatusCode, b)
		}
		t.Logf("smoke test passed (komodo-core %s: read-only boot on MongoDB, /version, UI index, admin JWT, wrong password refused, authorized read; user %s)", t.Want, u)
	})
}

func init() {
	// On a read-only rootfs with the Docker socket: periphery generates its TLS certificate and key pair, answers
	// /version over HTTPS, and the bundled docker CLI with the compose and buildx plugins talks to the daemon as
	// uid 1001 through the socket's group.
	register("komodo-periphery", func(t *T) {
		const sock = "/var/run/docker.sock"
		u := t.User("1001")
		// --version prints the komodo_client crate version (2.3.3 in the 2.3.4 tag); /version below must equal Want
		t.Contains(t.RunAny("--version"), "periphery ", "periphery --version")
		bb := envOr("BUSYBOX_IMAGE", "ghcr.io/quenchworks/images/busybox@sha256:041302c8da3a2e182ecc2eac3c56c4f47a13c03cc284d255489c0be741893b64")
		t.Docker("pull", "-q", bb) // so the output below is only stat's
		out := strings.Fields(t.Docker("run", "--rm", "--user", "0", "--entrypoint", "stat", "-v", sock+":"+sock, bb, "-c", "%g", sock))
		gid := out[len(out)-1]
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--tmpfs", "/config/keys:rw,uid=1001,gid=1001",
			"--tmpfs", "/etc/komodo:rw,uid=1001,gid=1001", "-v", sock + ":" + sock, "--group-add", gid, "-p", "127.0.0.1:18185:8120"})
		cl := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} // #nosec G402 -- self-signed cert periphery generates at start
		t.waitFor(60, time.Second, name, "periphery never answered /version over HTTPS", func() bool {
			if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
				t.Fatalf("periphery exited\n%s", t.Logs(name))
			}
			resp, err := cl.Get("https://127.0.0.1:18185/version")
			if err != nil {
				return false
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return resp.StatusCode == 200 && strings.TrimSpace(string(b)) == t.Want
		})
		for _, args := range [][]string{{"version", "--format", "{{.Server.Version}}"}, {"compose", "version"}, {"buildx", "version"}} {
			if o, err := docker(append([]string{"exec", name, "/usr/bin/docker"}, args...)...); err != nil || strings.TrimSpace(o) == "" {
				t.Fatalf("docker %v in the container: %v %s", args, err, o)
			}
		}
		t.Logf("smoke test passed (komodo-periphery %s: read-only boot, HTTPS /version, docker + compose + buildx reach the daemon as uid 1001 via group %s; user %s)", t.Want, gid, u)
	})
}
