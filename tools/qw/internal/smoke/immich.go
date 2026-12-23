package smoke

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs with our postgresql (pgvector) and valkey, /data on a volume: the first admin sign-up
	// works and a second is refused, a wrong password is refused, an uploaded JPEG gets a thumbnail (its Rust addon on
	// our libvips, through the job queue in valkey), and the web app is served.
	register("immich-server", func(t *T) {
		const base = "http://127.0.0.1:18101"
		const pw, dbpw = "Smoke-Immich-2026!", "smoke-db-pass"
		t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		pg, kv := t.Name("pg"), t.Name("kv")
		t.Cleanup(func() { docker("rm", "-f", pg, kv) })
		t.Docker("run", "-d", "--name", pg, "--network", net, "-e", "POSTGRES_PASSWORD="+dbpw, "-e", "POSTGRES_DB=immich", "ghcr.io/quenchworks/images/postgresql:18.7")
		// valkey with no config runs protected mode and drops remote clients without a password (EPIPE in Immich)
		t.Docker("run", "-d", "--name", kv, "--network", net, "ghcr.io/quenchworks/images/valkey:9.1.3", "--requirepass", "kvpw")
		t.waitCount(pg, "ready to accept connections", 2, 60)
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/data",
			"-e", "DB_HOSTNAME=" + pg, "-e", "DB_USERNAME=postgres", "-e", "DB_PASSWORD=" + dbpw, "-e", "DB_DATABASE_NAME=immich",
			"-e", "DB_VECTOR_EXTENSION=pgvector", "-e", "REDIS_HOSTNAME=" + kv, "-e", "REDIS_PASSWORD=kvpw", "-p", "127.0.0.1:18101:2283"})
		t.WaitHTTP(base+"/api/server/ping", 240, name)

		c := &http.Client{Timeout: 30 * time.Second}
		do := func(method, path, ctype, token string, body io.Reader) (int, []byte) {
			req, _ := http.NewRequest(method, base+path, body)
			if ctype != "" {
				req.Header.Set("Content-Type", ctype)
			}
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			r, err := c.Do(req)
			if err != nil {
				return 0, []byte(err.Error())
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, b
		}
		js := func(path, body string) (int, []byte) {
			return do("POST", path, "application/json", "", strings.NewReader(body))
		}
		if code, b := js("/api/auth/admin-sign-up", `{"email":"smoke@example.com","password":"`+pw+`","name":"Smoke"}`); code != http.StatusCreated {
			t.Fatalf("admin sign-up: %d %s\n%s", code, b, t.Logs(name))
		}
		if code, _ := js("/api/auth/admin-sign-up", `{"email":"intruder@example.com","password":"`+pw+`","name":"X"}`); code < 400 {
			t.Fatalf("a second admin sign-up answered %d", code)
		}
		if code, _ := js("/api/auth/login", `{"email":"smoke@example.com","password":"wrong-password-1"}`); code < 400 {
			t.Fatalf("a wrong password answered %d", code)
		}
		code, b := js("/api/auth/login", `{"email":"smoke@example.com","password":"`+pw+`"}`)
		var login struct {
			AccessToken string `json:"accessToken"`
		}
		if code != http.StatusCreated || json.Unmarshal(b, &login) != nil || login.AccessToken == "" {
			t.Fatalf("login: %d %s", code, b)
		}

		// a 320x240 JPEG with a gradient, so the thumbnail has real content to resize
		img := image.NewRGBA(image.Rect(0, 0, 320, 240))
		for y := 0; y < 240; y++ {
			for x := 0; x < 320; x++ {
				img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
			}
		}
		var pic bytes.Buffer
		if err := jpeg.Encode(&pic, img, nil); err != nil {
			t.Fatalf("encode jpeg: %v", err)
		}
		var form bytes.Buffer
		mw := multipart.NewWriter(&form)
		now := time.Now().UTC().Format(time.RFC3339)
		_ = mw.WriteField("fileCreatedAt", now)
		_ = mw.WriteField("fileModifiedAt", now)
		fw, _ := mw.CreateFormFile("assetData", "smoke.jpg")
		_, _ = fw.Write(pic.Bytes())
		_ = mw.Close()
		code, b = do("POST", "/api/assets", mw.FormDataContentType(), login.AccessToken, &form)
		var asset struct {
			ID string `json:"id"`
		}
		if code != http.StatusCreated || json.Unmarshal(b, &asset) != nil || asset.ID == "" {
			t.Fatalf("upload: %d %s\n%s", code, b, t.Logs(name))
		}
		var thumb []byte
		t.waitFor(60, 2*time.Second, name, "no thumbnail for the uploaded JPEG", func() bool {
			code, thumb = do("GET", "/api/assets/"+asset.ID+"/thumbnail?size=thumbnail", "", login.AccessToken, nil)
			return code == http.StatusOK && len(thumb) > 100
		})
		t.Logf("thumbnail: %d bytes", len(thumb))

		if code, b := do("GET", "/", "", "", nil); code != http.StatusOK || !bytes.Contains(b, []byte("<html")) {
			t.Fatalf("web app: %d %.200s", code, b)
		}
	})
}
