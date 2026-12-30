package smoke

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

func init() {
	// Upstream's default path: TLS on 9200 with the self-signed certificate oCIS generates (its built-in
	// IDP refuses an http OCIS_URL). OCIS_URL must also be reachable from inside the container: uploads go
	// through OCIS_URL/data, so it names the container port, not the host mapping. On a read-only root with one volume: the first start runs `ocis init` (config and secrets on the
	// volume) and serves status.php; the admin uploads a file over WebDAV with basic auth and reads it
	// back, a wrong password is refused. A restart skips init, keeps the config and the file.
	register("ocis", func(t *T) { infiniteScale(t, "ocis", "OCIS_") })
	// OpenCloud continues oCIS: same protocol and paths, other names.
	register("opencloud", func(t *T) { infiniteScale(t, "opencloud", "OC_") })
}

func infiniteScale(t *T, bin, env string) {
	const base = "https://127.0.0.1:19200"
	const pw = "Smoke-Files-2026!"
	t.User("1001")
	// `ocis version` also lists running services over NATS and exits 1 without them
	v := t.RunEntryAny("/usr/bin/"+bin, "version")
	t.Logf("%s", strings.TrimSpace(v))
	if t.Want != "" {
		t.Contains(v, t.Want, bin+" version")
	}

	app, data := t.Name(""), t.Name("data")
	t.Docker("volume", "create", data)
	t.Cleanup(func() { docker("volume", "rm", "-f", data) })
	start := func() {
		t.Start(app, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", data + ":/var/lib/" + bin,
			"-p", "127.0.0.1:19200:9200", "-e", "ADMIN_PASSWORD=" + pw, "-e", env + "INSECURE=true",
			"-e", env + "URL=https://localhost:9200", "-e", "PROXY_ENABLE_BASIC_AUTH=true"})
		t.waitFor(240, time.Second, app, "status.php never answered", func() bool {
			// status.php is indented JSON ("installed": true), so decode it rather than match text
			c, b, _ := ocisDo("GET", base+"/status.php", "", nil)
			var st struct{ Installed bool }
			return c == 200 && json.Unmarshal([]byte(b), &st) == nil && st.Installed
		})
	}
	start()

	auth := func(p string) map[string]string {
		return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:"+p))}
	}
	const file = base + "/remote.php/webdav/smoke.txt"
	const body = "quenchworks smoke"
	put := func() int {
		c, _, _ := ocisDo("PUT", file, body, auth(pw))
		return c
	}
	// the storage services come up after the proxy: retry the first upload
	var c int
	t.waitFor(60, 2*time.Second, app, "WebDAV upload never succeeded", func() bool { c = put(); return c == 201 || c == 204 })
	// the embedded web UI, and the sign-in page of the built-in identity provider
	if c, b, _ := ocisDo("GET", base+"/", "", nil); c != 200 || !strings.Contains(b, "<script") {
		t.Fatalf("web UI: %d %.200q", c, b)
	}
	if c, b, _ := ocisDo("GET", base+"/signin/v1/identifier", "", nil); c != 200 || !strings.Contains(b, "<script") {
		t.Fatalf("sign-in page: %d %.200q", c, b)
	}
	if c, _, _ := ocisDo("GET", file, "", auth("wrong-password")); c != 401 {
		t.Fatalf("a wrong password got %d, want 401", c)
	}
	if c, b, _ := ocisDo("GET", file, "", auth(pw)); c != 200 || b != body {
		t.Fatalf("read back: %d %q", c, b)
	}

	t.Docker("rm", "-f", app)
	start()
	// status.php answers before the storage services register again (502 until then): retry the read
	var b string
	t.waitFor(60, 2*time.Second, app, "file not readable after a restart", func() bool {
		c, b, _ = ocisDo("GET", file, "", auth(pw))
		return c == 200
	})
	if b != body {
		t.Fatalf("after a restart: %q", b)
	}
}

// ocisDo sends one request through the self-signed-TLS client.
func ocisDo(method, url, body string, hdr map[string]string) (int, string, http.Header) {
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	r, err := insecure.Do(req)
	if err != nil {
		return 0, err.Error(), nil
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b), r.Header
}
