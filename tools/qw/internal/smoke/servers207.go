package smoke

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

func init() {
	register("qbittorrent", func(t *T) {
		const b = "http://127.0.0.1:18080"
		u := t.User("1001")
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/config:rw,uid=1001,gid=1001", "--tmpfs", "/downloads:rw,uid=1001,gid=1001",
			"--tmpfs", "/tmp:rw,mode=1777", "-p", "127.0.0.1:18080:8080"})
		var pass string
		t.waitFor(60, time.Second, name, "no temporary web UI password in the log", func() bool {
			if s := t.Docker("inspect", "-f", "{{.State.Status}}", name); s != "running" {
				t.Fatalf("container died during startup\n%s", t.Logs(name))
			}
			if i := strings.Index(t.Logs(name), "provided for this session: "); i >= 0 {
				pass = strings.Fields(t.Logs(name)[i+len("provided for this session: "):])[0]
			}
			return pass != ""
		})
		jar, _ := cookiejar.New(nil)
		// qBittorrent rejects a Host header whose port is not its own (8080), so send that one
		c := &http.Client{Jar: jar, Timeout: 10 * time.Second, Transport: hostRT{"127.0.0.1:8080"}}
		get := func(path string) string {
			r, err := c.Get(b + path)
			if err != nil {
				t.Fatalf("GET %s: %v", path, err)
			}
			defer r.Body.Close()
			body, _ := io.ReadAll(r.Body)
			return string(body)
		}
		r, err := c.PostForm(b+"/api/v2/auth/login", url.Values{"username": {"admin"}, "password": {pass}})
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK && r.StatusCode != http.StatusNoContent {
			t.Fatalf("login with the temporary password answered %d: %s", r.StatusCode, body)
		}
		v := get("/api/v2/app/version")
		t.Match(v, `^v[0-9]+\.[0-9]+\.[0-9]+`, "version")
		if t.Want != "" {
			t.Contains(v, "v"+t.Want, "version")
		}
		if p := get("/api/v2/app/defaultSavePath"); p != "/downloads" {
			t.Fatalf("default save path is %q, want /downloads", p)
		}
		t.Contains(get("/"), "qBittorrent", "web UI")
		t.Logf("smoke test passed (%s, Web API login, save path /downloads, read-only rootfs, uid %s)", v, u)
	})
}

type hostRT struct{ host string }

func (h hostRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r.Host = h.host
	return http.DefaultTransport.RoundTrip(r)
}
