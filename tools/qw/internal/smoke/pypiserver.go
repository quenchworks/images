package smoke

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func init() {
	// On a read-only root with a bcrypt htpasswd: the version, the index page, an anonymous upload refused, a
	// wheel uploaded with credentials (the form twine sends), listed on /simple/ and downloaded back.
	register("pypiserver", func(t *T) {
		t.User("1001")
		if v := strings.TrimSpace(t.RunAny("--version")); t.Want != "" && v != t.Want {
			t.Fatalf("pypi-server --version = %q, want %s", v, t.Want)
		}
		dir := t.TempDir()
		h, _ := bcrypt.GenerateFromPassword([]byte("Quench-Smoke-2026"), bcrypt.DefaultCost)
		if err := os.WriteFile(filepath.Join(dir, "htpasswd"), []byte("smoke:"+string(h)+"\n"), 0o644); err != nil {
			t.Fatalf("htpasswd: %v", err)
		}
		app := t.Name("")
		t.Start(app, []string{"--read-only", "--tmpfs", "/tmp", "--tmpfs", "/data/packages:uid=1001,gid=1001",
			"-v", dir + ":/etc/pypiserver:ro", "-p", "127.0.0.1:18080:8080"},
			"run", "-p", "8080", "-P", "/etc/pypiserver/htpasswd", "-a", "update", "/data/packages")
		const base = "http://127.0.0.1:18080"
		t.waitFor(60, time.Second, app, "the index never answered", func() bool { c, _ := Get(base + "/"); return c == 200 })
		if c, b := Get(base + "/"); !strings.Contains(b, "pypiserver") {
			t.Fatalf("index page: %d", c)
		}

		// a minimal wheel: METADATA is enough for the index
		const file = "quench_smoke-1.0.0-py3-none-any.whl"
		var whl bytes.Buffer
		zw := zip.NewWriter(&whl)
		w, _ := zw.Create("quench_smoke-1.0.0.dist-info/METADATA")
		w.Write([]byte("Metadata-Version: 2.1\nName: quench-smoke\nVersion: 1.0.0\n"))
		zw.Close()
		form := func() (string, string) {
			var b bytes.Buffer
			mw := multipart.NewWriter(&b)
			for k, v := range map[string]string{":action": "file_upload", "name": "quench-smoke", "version": "1.0.0", "filetype": "bdist_wheel", "pyversion": "py3"} {
				mw.WriteField(k, v)
			}
			fw, _ := mw.CreateFormFile("content", file)
			fw.Write(whl.Bytes())
			mw.Close()
			return b.String(), mw.FormDataContentType()
		}
		body, ct := form()
		if c, b, _ := psiDo("POST", base+"/", body, map[string]string{"Content-Type": ct}); c != 401 && c != 403 {
			t.Fatalf("anonymous upload was not refused: %d %s", c, b)
		}
		body, ct = form()
		auth := map[string]string{"Content-Type": ct, "Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("smoke:Quench-Smoke-2026"))}
		if c, b, _ := psiDo("POST", base+"/", body, auth); c != 200 {
			t.Fatalf("upload: %d %s", c, b)
		}
		if c, b := Get(base + "/simple/quench-smoke/"); c != 200 || !strings.Contains(b, file) {
			t.Fatalf("/simple/quench-smoke/: %d %s", c, b)
		}
		if c, b := Get(base + "/packages/" + file); c != 200 || len(b) != whl.Len() {
			t.Fatalf("download: %d, %d bytes (want %d)", c, len(b), whl.Len())
		}
	})
}
