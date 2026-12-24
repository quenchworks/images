package smoke

import (
	"debug/elf"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func init() {
	register("cosmian-kms", func(t *T) {
		const b = "http://127.0.0.1:19998"
		u := t.User("1001")
		vol, name := t.Name("state"), t.Name("")
		t.Cleanup(func() { docker("volume", "rm", vol) })
		// 5.30.0 refuses to start unauthenticated on 0.0.0.0; the smoke test runs it without auth on purpose
		// (the image default stays secure), and earlier versions ignore the variable
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/var/lib/cosmian", "-p", "19998:9998",
			"-e", "KMS_INSECURE_ALLOW_UNAUTHENTICATED=true"})
		v := t.WaitHTTP(b+"/version", 40, name)
		t.Match(strings.Trim(v, `"`), `[0-9]+\.[0-9]+\.[0-9]+`, "version endpoint semver")
		bin := filepath.Join(t.TempDir(), "cosmian_kms")
		t.Docker("cp", name+":/usr/bin/cosmian_kms", bin)
		ef, err := elf.Open(bin)
		if err != nil {
			t.Fatalf("not an ELF binary: %v", err)
		}
		libs, _ := ef.ImportedLibraries()
		ef.Close()
		if !regexp.MustCompile(`libssl`).MatchString(strings.Join(libs, " ")) {
			t.Fatalf("binary does not link libssl dynamically; a private OpenSSL was baked in (%v)", libs)
		}
		c, _ := Post(b+"/kmip/2_1", "application/json", `{"tag":"Query","type":"Structure","value":[]}`)
		if c == 0 {
			t.Fatalf("no response at all from the KMIP endpoint")
		}
		t.Logf("smoke test passed (nonroot %s, /version %s, dynamic libssl, KMIP route answered %d)", u, v, c)
	})
	register("dagger", func(t *T) {
		v := t.RunEntry("/usr/local/bin/dagger", "version")
		if t.Want != "" {
			t.Contains(v, "v"+t.Want, "cli version")
		}
		t.Contains(v, "image://ghcr.io/quenchworks/images/dagger:", "default runner is this image")
		name := t.Name("")
		t.Start(name, []string{"--privileged"})
		t.Docker("exec", name, "mkdir", "-p", "/tmp/m")
		dargs := func(args ...string) []string {
			return append([]string{"exec", "-e", "_EXPERIMENTAL_DAGGER_RUNNER_HOST=unix:///run/dagger/engine.sock", "-w", "/tmp/m", name, "timeout", "300", "dagger"}, args...)
		}
		dx := func(args ...string) (string, error) { return docker(dargs(args...)...) }
		// a hung engine says where it hangs: Go prints every goroutine on SIGQUIT
		fail := func(what, out string) {
			docker("exec", name, "sh", "-c", "kill -QUIT $(pidof dagger-engine)")
			time.Sleep(3 * time.Second)
			t.Fatalf("%s: %s\n%s", what, out, t.Logs(name))
		}
		// stdout alone: progress goes to stderr and, combined, can land mid-line ("Containerquench")
		dout := func(args ...string) string {
			c := exec.Command("docker", dargs(append([]string{"--progress=plain"}, args...)...)...)
			var progress strings.Builder
			c.Stderr = &progress
			out, err := c.Output()
			if err != nil {
				fail("dagger "+strings.Join(args, " "), fmt.Sprintf("%v\n%s\n%s", err, out, progress.String()))
			}
			return string(out)
		}
		t.waitFor(90, 2*time.Second, name, "engine did not come up", func() bool { _, err := dx("core", "version"); return err == nil })
		out := dout("-c", "container | from cgr.dev/chainguard/busybox:latest | with-exec -- echo quench | stdout")
		t.Match(out, `(?m)^quench$`, "container through the engine")
		// a Go module on the built-in SDK, whose files the image carries: codegen, build and call
		mod := t.TempDir()
		os.WriteFile(filepath.Join(mod, "dagger.json"), []byte(`{"name":"hello","engineVersion":"v`+t.Want+`","sdk":{"source":"go"}}`), 0o644)
		os.WriteFile(filepath.Join(mod, "main.go"), []byte("package main\n\ntype Hello struct{}\n\nfunc (m *Hello) Echo(s string) string { return s }\n"), 0o644)
		t.Docker("cp", mod+"/.", name+":/tmp/m")
		if out, err := dx("functions", "-m", "."); err != nil || !strings.Contains(out, "echo") {
			fail("Go module did not load", out)
		}
		out = dout("call", "-m", ".", "echo", "--s=quench")
		t.Match(out, `(?m)^quench$`, "Go module call")
		t.Logf("smoke test passed (%s)", strings.SplitN(v, "\n", 2)[0])
	})
	register("forgejo", func(t *T) {
		t.Match(t.RunEntry("/usr/bin/forgejo", "--version"), `(?i)version\s+[0-9]+\.[0-9]+\.[0-9]+`, "version not stamped")
		forgePush(t, "/usr/bin/forgejo")
		t.Logf("smoke test passed (nonroot uid: %s)", t.User("1001"))
	})
	register("gitea", func(t *T) {
		t.RunEntry("/usr/bin/gitea", "--version")
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw", "--tmpfs", "/data:rw,uid=1001,gid=1001", "--tmpfs", "/etc/gitea:rw,uid=1001,gid=1001",
			"-p", "3000:3000", "-e", "GITEA_APP_INI=/etc/gitea/app.ini", "--entrypoint", "/bin/sh"}, "-c", `cat > /etc/gitea/app.ini <<INI
APP_NAME = QuenchWorks Gitea smoke
RUN_MODE = prod
[server]
HTTP_ADDR = 0.0.0.0
HTTP_PORT = 3000
[log]
MODE = console
LEVEL = info
INI
exec /usr/bin/gitea web --config /etc/gitea/app.ini`)
		t.waitFor(60, time.Second, name, "gitea did not serve /", func() bool {
			if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
				t.Fatalf("container exited early\n%s", t.Logs(name))
			}
			c, _ := Get("http://127.0.0.1:3000/")
			return c == 200
		})
		t.Docker("rm", "-f", name)
		forgePush(t, "/usr/bin/gitea")
		t.Logf("smoke test passed (nonroot uid: %s, read-only rootfs, install page served without a DB)", t.User("1001"))
	})
}

// hostGit runs git on the host in dir, as a plain client of a server under test.
func (t *T) hostGit(server, dir string, args ...string) {
	c := exec.Command("git", append([]string{"-c", "user.name=q", "-c", "user.email=q@example.test"}, args...)...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s\n%s", args[0], err, out, t.Logs(server))
	}
}

// clonePush clones url and pushes a commit back. The server's git needs /bin/sh, and its
// hooks need /usr/bin/env and often bash: a missing one rejects every push.
func (t *T) clonePush(server, url string) {
	w := t.TempDir()
	t.hostGit(server, w, "clone", "-q", url, "w")
	t.hostGit(server, w+"/w", "commit", "-q", "--allow-empty", "-m", "proof")
	t.hostGit(server, w+"/w", "push", "-q", "origin", "HEAD:main")
}

// postJSON fails the test unless the call returns 2xx, and gives back the body.
func (t *T) postJSON(server, url, auth, body string) string {
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v\n%s", url, err, t.Logs(server))
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode/100 != 2 {
		t.Fatalf("POST %s: %d %s\n%s", url, res.StatusCode, b, t.Logs(server))
	}
	return string(b)
}

// forgePush creates a repository in Gitea or Forgejo, clones it and pushes to it.
func forgePush(t *T, bin string) {
	name := t.Name("")
	t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,exec", "--tmpfs", "/data:rw,exec,uid=1001,gid=1001", "-p", "127.0.0.1:18131:3000",
		"-e", "GITEA_WORK_DIR=/data", "--entrypoint", "/bin/sh"}, "-c", `cat > /data/app.ini <<INI
[database]
DB_TYPE = sqlite3
PATH = /data/forge.db
[server]
HTTP_PORT = 3000
[security]
INSTALL_LOCK = true
SECRET_KEY = quench-smoke
INI
exec `+bin+` web --config /data/app.ini`)
	t.waitFor(60, time.Second, name, "no healthy API", func() bool {
		c, _ := Get("http://127.0.0.1:18131/api/healthz")
		return c == 200
	})
	if out, err := docker("exec", name, bin, "--config", "/data/app.ini", "admin", "user", "create", "--admin", "--username", "quench",
		"--password", "Quench-smoke-2026", "--email", "q@example.test", "--must-change-password=false"); err != nil {
		t.Fatalf("admin user: %s\n%s", out, t.Logs(name))
	}
	t.postJSON(name, "http://127.0.0.1:18131/api/v1/user/repos", "Basic "+base64.StdEncoding.EncodeToString([]byte("quench:Quench-smoke-2026")),
		`{"name":"smoke","auto_init":true,"default_branch":"main"}`)
	t.clonePush(name, "http://quench:Quench-smoke-2026@127.0.0.1:18131/quench/smoke.git")
	t.Logf("repository created, cloned and pushed to")
}
