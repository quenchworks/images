package smoke

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

// verdaccioTarball is a minimal npm package tarball: package/package.json only.
func verdaccioTarball(pkgJSON string) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "package/package.json", Mode: 0o644, Size: int64(len(pkgJSON))})
	tw.Write([]byte(pkgJSON))
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func init() {
	// On a read-only root with the image's own config: the version, /-/ping and the UI, a user registered, a
	// package published with that user's token and read back, an anonymous publish refused, and a package
	// proxied from the npmjs uplink.
	register("verdaccio", func(t *T) {
		t.User("1001")
		if v := strings.TrimSpace(t.RunAny("--version")); t.Want != "" && v != "v"+t.Want {
			t.Fatalf("verdaccio --version = %q, want v%s", v, t.Want)
		}
		app := t.Name("")
		t.Start(app, []string{"--read-only", "--tmpfs", "/tmp", "--tmpfs", "/verdaccio/storage:uid=1001,gid=1001", "-p", "127.0.0.1:14873:4873"})
		const base = "http://127.0.0.1:14873"
		t.waitFor(60, time.Second, app, "/-/ping never answered", func() bool { c, _ := Get(base + "/-/ping"); return c == 200 })
		if c, b := Get(base + "/"); c != 200 || !strings.Contains(b, "Verdaccio") {
			t.Fatalf("UI page: %d", c)
		}

		user := `{"name":"smoke","password":"Quench-Smoke-2026"}`
		c, b, _ := psiDo("PUT", base+"/-/user/org.couchdb.user:smoke", user, map[string]string{"Content-Type": "application/json"})
		var reg struct{ Token string }
		if c != 201 || json.Unmarshal([]byte(b), &reg) != nil || reg.Token == "" {
			t.Fatalf("register: %d %s", c, b)
		}

		const name, ver = "quench-smoke-pkg", "1.0.0"
		tgz := verdaccioTarball(`{"name":"` + name + `","version":"` + ver + `"}`)
		sum := sha1.Sum(tgz)
		doc, _ := json.Marshal(map[string]any{
			"_id": name, "name": name, "dist-tags": map[string]string{"latest": ver},
			"versions": map[string]any{ver: map[string]any{"name": name, "version": ver,
				"dist": map[string]string{"shasum": hex.EncodeToString(sum[:]), "tarball": base + "/" + name + "/-/" + name + "-" + ver + ".tgz"}}},
			"_attachments": map[string]any{name + "-" + ver + ".tgz": map[string]any{
				"content_type": "application/octet-stream", "data": base64.StdEncoding.EncodeToString(tgz), "length": len(tgz)}},
		})
		if c, b, _ := psiDo("PUT", base+"/"+name, string(doc), map[string]string{"Content-Type": "application/json"}); c != 401 && c != 403 {
			t.Fatalf("anonymous publish was not refused: %d %s", c, b)
		}
		auth := map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + reg.Token}
		if c, b, _ := psiDo("PUT", base+"/"+name, string(doc), auth); c != 201 {
			t.Fatalf("publish: %d %s", c, b)
		}
		if c, b := Get(base + "/" + name); c != 200 || !strings.Contains(b, `"`+ver+`"`) {
			t.Fatalf("read back: %d %s", c, b)
		}
		if c, _ := Get(base + "/" + name + "/-/" + name + "-" + ver + ".tgz"); c != 200 {
			t.Fatalf("tarball: %d", c)
		}
		// the npmjs uplink, through the image's CA bundle
		t.waitFor(10, 3*time.Second, app, "left-pad never came through the npmjs uplink", func() bool {
			c, b := Get(base + "/left-pad")
			return c == 200 && strings.Contains(b, `"1.3.0"`)
		})
	})
}
