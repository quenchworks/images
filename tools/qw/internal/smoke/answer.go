package smoke

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

func init() {
	// Against PostgreSQL on a read-only rootfs: a failed unattended install or upgrade ends with an error and never opens the
	// installer, then the first admin from the environment, a question with a picture and an answer that a visitor reads
	// without an account, and the same after a restart. The crafted picture of CVE-2023-36308 must not stop the server.
	register("answer", func(t *T) {
		const base, mail, pw = "http://127.0.0.1:19007", "admin@example.com", "Smoke-Admin-2026"
		u := t.User("1001")
		t.Contains(t.RunAny("--version"), t.Want, "answer --version")
		network, pg, name, vol := t.Name("net"), t.Name("pg"), t.Name(""), t.Name("vol")
		t.Docker("network", "create", network)
		t.Cleanup(func() { docker("network", "rm", network) })
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		t.Cleanup(func() { docker("rm", "-f", pg, name) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", network, "-v", vol + ":/data"}
		auto := append(append([]string{}, flags...), "-e", "AUTO_INSTALL=1", "-e", "DB_TYPE=postgres", "-e", "DB_HOST="+pg+":5432",
			"-e", "DB_USERNAME=postgres", "-e", "DB_PASSWORD=pw", "-e", "DB_NAME=answer", "-e", "LANGUAGE=en_US", "-e", "SITE_NAME=Quench QA",
			"-e", "SITE_URL="+base, "-e", "CONTACT_EMAIL="+mail, "-e", "ADMIN_NAME=smoke", "-e", "ADMIN_EMAIL="+mail,
			"-e", "ADMIN_PASSWORD="+pw, "-e", "EXTERNAL_CONTENT_DISPLAY=always_display")
		// ends runs a command that must end by itself; an open installer would run until the limit.
		ends := func(what string, ok bool, f []string, args ...string) string {
			out, code := t.RunAnyFor(time.Minute, f, args...)
			if (code == 0) != ok || strings.Contains(out, "installation service will run") {
				t.Fatalf("%s: exit %d\n%s", what, code, out)
			}
			return out
		}
		ends("an unattended install without its database", false, auto, "init")
		ends("an upgrade without a config", false, flags, "upgrade")

		t.Docker("run", "-d", "--name", pg, "--network", network, "-e", "POSTGRES_PASSWORD=pw", "-e", "POSTGRES_DB=answer",
			envOr("PG_IMAGE", "ghcr.io/quenchworks/images/postgresql:18.6"))
		pgUp := func() {
			t.waitFor(60, time.Second, pg, "postgres never accepted a query", func() bool {
				_, err := docker("exec", "-e", "PGPASSWORD=pw", pg, "psql", "-h", "127.0.0.1", "-U", "postgres", "-d", "answer", "-tAc", "select 1")
				return err == nil
			})
		}
		pgUp()
		ends("the unattended install", true, auto, "init")
		t.Contains(ends("a second install", true, auto, "init"), "do nothing", "a second install does not see the first")
		ends("the upgrade", true, flags, "upgrade")
		t.Docker("stop", pg)
		ends("init with an installed, unreachable database", false, flags, "init")
		ends("an upgrade that cannot reach its database", false, flags, "upgrade")
		t.Docker("start", pg)
		pgUp()

		t.Start(name, append(append([]string{}, flags...), "-p", "127.0.0.1:19007:8080"))
		up := func() {
			t.waitFor(60, time.Second, name, "/healthz never answered 200", func() bool { c, _ := Get(base + "/healthz"); return c == 200 })
		}
		up()
		_, page := Get(base + "/")
		t.Contains(page, "Quench QA", "the home page does not name the site")
		if c, b := Get(base + t.Match(page, `/static/js/[A-Za-z0-9_.-]+\.js`, "the web app's script")); c != 200 || len(b) < 1<<16 {
			t.Fatalf("the web app's script: %d with %d bytes", c, len(b))
		}

		const api = base + "/answer/api/v1"
		hdr := map[string]string{"Content-Type": "application/json"}
		send := func(method, path string, body any, into any) {
			b, _ := json.Marshal(body)
			c, out := DoH(method, api+path, string(b), hdr)
			var env struct{ Data json.RawMessage }
			if c != 200 || json.Unmarshal([]byte(out), &env) != nil || (into != nil && json.Unmarshal(env.Data, into) != nil) {
				t.Fatalf("%s %s: %d %.400s\n%s", method, path, c, out, t.Logs(name))
			}
		}
		if c, _ := DoH("POST", api+"/user/login/email", `{"e_mail":"`+mail+`","pass":"wrong-password"}`, hdr); c == 200 {
			t.Fatalf("a wrong password signs in")
		}
		if c, _ := DoH("POST", api+"/question", `{"title":"Nobody asks this","content":"x","tags":[]}`, hdr); c != 401 {
			t.Fatalf("a question without an account: %d, want 401", c)
		}
		var login struct {
			AccessToken string `json:"access_token"`
			RoleID      int    `json:"role_id"`
		}
		send("POST", "/user/login/email", map[string]string{"e_mail": mail, "pass": pw}, &login)
		if login.RoleID != 2 {
			t.Fatalf("the first account is not the admin: role %d", login.RoleID)
		}
		hdr["Authorization"] = login.AccessToken

		upload := func(source, fname string, b []byte) (int, string) {
			var body bytes.Buffer
			mw := multipart.NewWriter(&body)
			mw.WriteField("source", source)
			fw, _ := mw.CreateFormFile("file", fname)
			fw.Write(b)
			mw.Close()
			req, _ := http.NewRequest("POST", api+"/file", &body)
			req.Header.Set("Authorization", hdr["Authorization"])
			req.Header.Set("Content-Type", mw.FormDataContentType())
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return 0, err.Error()
			}
			defer resp.Body.Close()
			rb, _ := io.ReadAll(resp.Body)
			var r struct{ Data string }
			json.Unmarshal(rb, &r)
			return resp.StatusCode, r.Data
		}
		var good bytes.Buffer
		png.Encode(&good, image.NewNRGBA(image.Rect(0, 0, 200, 150)))
		c, avatar := upload("avatar", "me.png", good.Bytes())
		if c != 200 || !strings.HasPrefix(avatar, base) {
			t.Fatalf("a profile picture: %d %q\n%s", c, avatar, t.Logs(name))
		}
		_, thumb := Get(avatar + "?s=48")
		if cfg, err := png.DecodeConfig(strings.NewReader(thumb)); err != nil || cfg.Width != 48 || cfg.Height != 48 {
			t.Fatalf("the thumbnail: %v %+v\n%s", err, cfg, t.Logs(name))
		}
		crafted, evil := upload("avatar", "evil.png", paletteOverflowBMP())
		if strings.HasPrefix(evil, base) {
			Get(evil + "?s=48")
		}
		time.Sleep(time.Second)
		if c, _ := Get(base + "/healthz"); c != 200 || t.Docker("inspect", "-f", "{{.State.Running}} {{.RestartCount}}", name) != "true 0" {
			t.Fatalf("the crafted picture stopped the server\n%s", t.Logs(name))
		}
		c, shot := upload("post", "shot.png", good.Bytes())
		if c != 200 {
			t.Fatalf("a picture in a question: %d\n%s", c, t.Logs(name))
		}

		var q struct{ ID string }
		send("POST", "/question", map[string]any{"title": "Why is the kiln cold today?", "content": "It reads **quench-42**. ![shot](" + shot + ")",
			"tags": []map[string]string{{"slug_name": "kiln", "display_name": "kiln", "original_text": "", "parsed_text": ""}}}, &q)
		send("POST", "/answer", map[string]any{"question_id": q.ID, "content": "The burner is off, light it with `kiln on`."}, nil)
		reads := func(when string) {
			// the page a visitor or a search engine gets, before any script runs
			_, p := Get(base + "/questions/" + q.ID)
			if !strings.Contains(p, "<strong>quench-42</strong>") || !strings.Contains(p, "burner is off") {
				t.Fatalf("%s: a visitor does not see the question and its answer\n%.600s\n%s", when, p, t.Logs(name))
			}
			if c, b := Get(shot); c != 200 || len(b) < 50 {
				t.Fatalf("%s: the picture: %d with %d bytes", when, c, len(b))
			}
		}
		reads("at first")
		_, found := Get(api + "/search?q=kiln&page=1&size=10&order=relevance")
		t.Contains(found, "kiln cold", "the search does not find the question")
		t.Docker("restart", name)
		up()
		reads("after a restart")
		t.Logf("smoke test passed (answer %s: failed installs and upgrades end with an error, first admin from the environment, question with a picture, answer, search and thumbnails, all there after a restart, crafted picture (HTTP %d) with the server up; user %s)", t.Want, crafted, u)
	})
}
