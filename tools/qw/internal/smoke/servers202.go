package smoke

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func init() {
	// Read-only root, nonroot, the watched folder on a volume. Checks: the web UI, /api/system with an API key from
	// the environment reports the release version, a wrong key is refused, and a zip dropped into the watched folder
	// is extracted (the pure-Go decoder path) into the sibling smoke/ folder with its content intact.
	register("unpackerr", func(t *T) {
		const base = "http://127.0.0.1:18212"
		key := strings.Repeat("smokekey", 8)
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/config", "-p", "127.0.0.1:18212:5656",
			"-e", "UN_WEBSERVER_API_KEYS_0_NAME=smoke", "-e", "UN_WEBSERVER_API_KEYS_0_KEY=" + key, "-e", "UN_WEBSERVER_API_KEYS_0_ROLES_0=admin",
			"-e", "UN_START_DELAY=1s", "-e", "UN_FOLDER_0_PATH=/config", "-e", "UN_FOLDER_0_INTERVAL=0s"})
		t.WaitHTTP(base+"/", 60, name)

		sys := func(k string) (int, string) {
			return DoH("GET", base+"/api/system", "", map[string]string{"X-Api-Key": k})
		}
		code, body := sys(key)
		if code != 200 {
			t.Fatalf("/api/system with the key: %d %.300s\n%s", code, body, t.Logs(name))
		}
		if t.Want != "" {
			t.Match(body, `"version":\s*"v?`+regexp.QuoteMeta(t.Want)+`"`, "system version")
		}
		if c, _ := sys(strings.Repeat("wrongkey", 8)); c == 200 {
			t.Fatalf("a wrong API key was accepted")
		}

		dir, err := os.MkdirTemp("", "unpackerr-smoke")
		if err != nil {
			t.Fatalf("temp dir: %v", err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		var zb bytes.Buffer
		zw := zip.NewWriter(&zb)
		f, _ := zw.Create("hello.txt")
		_, _ = f.Write([]byte("quenchworks smoke\n"))
		_ = zw.Close()
		zp := filepath.Join(dir, "smoke.zip")
		if err := os.WriteFile(zp, zb.Bytes(), 0o644); err != nil {
			t.Fatalf("write zip: %v", err)
		}
		t.Docker("cp", zp, name+":/config/smoke.zip")

		var got string
		t.waitFor(120, 1e9, name, "the zip in the watched folder was not extracted", func() bool {
			out, err := docker("cp", name+":/config", "-")
			if err != nil {
				return false
			}
			tr := tar.NewReader(strings.NewReader(out))
			for {
				h, err := tr.Next()
				if err != nil {
					return false
				}
				if strings.HasSuffix(h.Name, "config/smoke/hello.txt") {
					b, _ := io.ReadAll(tr)
					got = string(b)
					return true
				}
			}
		})
		if got != "quenchworks smoke\n" {
			t.Fatalf("extracted hello.txt has the wrong content: %q", got)
		}
		t.Logf("smoke test passed (unpackerr %s: read-only root, web UI, API key, version, wrong key refused, zip extracted from a watched folder)", t.Want)
	})
}
