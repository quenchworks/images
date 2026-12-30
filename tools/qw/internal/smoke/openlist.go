package smoke

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs, on SQLite and on PostgreSQL: no start without an admin password, the password stays out of the
	// log, the web setup is closed, files go in and out over WebDAV and survive a restart, strangers see nothing, a new
	// address in X-Forwarded-For does not unlock the sign-in. The crafted picture of CVE-2023-36308 must not stop it.
	register("openlist", func(t *T) {
		const base, pw = "http://127.0.0.1:19012", "Smoke-Admin-2026"
		u := t.User("1001")
		t.Contains(t.Run("version"), t.Want, "openlist version")
		for _, short := range []string{"", "seven77"} {
			if out, err := t.RunFlags([]string{"--read-only", "--tmpfs", "/var/lib/openlist:rw,uid=1001,gid=1001", "-e", "OPENLIST_ADMIN_PASSWORD=" + short}); err == nil || !strings.Contains(out, "set OPENLIST_ADMIN_PASSWORD") {
				t.Fatalf("it starts with the admin password %q: %v\n%s", short, err, out)
			}
		}
		basic := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:"+pw))}

		round := func(db string, env ...string) {
			name, data, files := t.Name(db), t.Name(db+"-data"), t.Name(db+"-files")
			t.Cleanup(func() { docker("rm", "-f", name); docker("volume", "rm", data, files) })
			t.Start(name, append(env, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", data+":/var/lib/openlist", "-v", files+":/files",
				"-e", "OPENLIST_ADMIN_PASSWORD="+pw, "-e", "OPENLIST_TRUSTED_PROXIES=127.0.0.1", "-p", "127.0.0.1:19012:5244"))
			up := func() {
				t.waitFor(60, time.Second, name, "/ping never answered", func() bool { c, b := Get(base + "/ping"); return c == 200 && b == "pong" })
			}
			up()

			// api returns the "code" and the "data" of the answer; OpenList sends HTTP 200 for most errors.
			token := ""
			api := func(method, path string, body, into any) int {
				raw, _ := json.Marshal(body)
				h := map[string]string{"Content-Type": "application/json"}
				if token != "" {
					h["Authorization"] = token
				}
				_, b := DoH(method, base+path, string(raw), h)
				var r struct {
					Code int             `json:"code"`
					Data json.RawMessage `json:"data"`
				}
				if err := json.Unmarshal([]byte(b), &r); err != nil {
					return -1
				}
				if into != nil && r.Code == 200 {
					if err := json.Unmarshal(r.Data, into); err != nil {
						t.Fatalf("%s: %v\n%s", path, err, b)
					}
				}
				return r.Code
			}
			login := func(password string) (string, int) {
				var r struct {
					Token string `json:"token"`
				}
				c := api("POST", "/api/auth/login", map[string]string{"username": "admin", "password": password}, &r)
				return r.Token, c
			}
			dav := func(method, path, body string, h map[string]string, want ...int) string {
				c, b := DoH(method, base+"/dav"+path, body, h)
				for _, w := range want {
					if c == w {
						return b
					}
				}
				t.Fatalf("%s /dav%s: %d, want %v\n%.300s\n%s", method, path, c, want, b, t.Logs(name))
				return ""
			}

			if c := api("POST", "/api/public/init/setup", map[string]string{"username": "thief", "password": "thief-1234"}, nil); c == 200 {
				t.Fatalf("the web setup is open")
			}
			var st struct{ Initialized bool }
			if c := api("GET", "/api/public/init_status", nil, &st); c != 200 || !st.Initialized {
				t.Fatalf("init_status: %d %v", c, st)
			}
			_, page := Get(base + "/")
			js := t.Match(page, `/assets/[A-Za-z0-9_.-]+\.js`, "the web app's script")
			for _, p := range []string{js, "/static/monaco-editor/vs/loader.js", "/static/mermaid/mermaid.min.js"} {
				if c, b := Get(base + p); c != 200 || len(b) < 1<<10 || strings.HasPrefix(b, "<!") {
					t.Fatalf("%s: %d with %d bytes", p, c, len(b))
				}
			}

			if _, c := login("wrong-password"); c != 401 {
				t.Fatalf("a wrong password: %d", c)
			}
			tok, c := login(pw)
			if c != 200 || tok == "" {
				t.Fatalf("the admin cannot sign in: %d\n%s", c, t.Logs(name))
			}
			token = tok
			add, _ := json.Marshal(map[string]any{"root_folder_path": "/files", "thumbnail": true, "show_hidden": true, "mkdir_perm": "755", "thumb_concurrency": "4", "video_thumb_pos": "20%"})
			if c := api("POST", "/api/admin/storage/create", map[string]any{"mount_path": "/disk", "driver": "Local", "order": 0, "addition": string(add)}, nil); c != 200 {
				t.Fatalf("add a local storage: %d\n%s", c, t.Logs(name))
			}

			const text = "stored by QuenchWorks"
			dav("PUT", "/disk/a.txt", text, nil, 401)
			// upstream lets the admin read over WebDAV; writing is a right to switch on (bit 9, "WebDAV manage")
			dav("MKCOL", "/disk/dir", "", basic, 403)
			var users struct{ Content []map[string]any }
			if c := api("GET", "/api/admin/user/list", nil, &users); c != 200 {
				t.Fatalf("list the accounts: %d", c)
			}
			for _, a := range users.Content {
				if a["username"] == "admin" {
					a["permission"] = int(a["permission"].(float64)) | 1<<9
					if c := api("POST", "/api/admin/user/update", a, nil); c != 200 {
						t.Fatalf("give the admin the right to write over WebDAV: %d", c)
					}
				}
			}
			dav("MKCOL", "/disk/dir", "", basic, 201)
			dav("PUT", "/disk/dir/a.txt", text, basic, 201, 204)
			var pic bytes.Buffer
			_ = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 400, 300)))
			dav("PUT", "/disk/dir/ok.png", pic.String(), basic, 201, 204)
			dav("PUT", "/disk/dir/evil.png", string(paletteOverflowBMP()), basic, 201, 204)
			read := func(when string) {
				if b := dav("GET", "/disk/dir/a.txt", "", basic, 200); b != text {
					t.Fatalf("%s: a.txt is %q", when, b)
				}
				t.Contains(dav("PROPFIND", "/disk/dir", "", basic, 207), "a.txt", when+": the folder over WebDAV")
				if b := t.Docker("exec", name, "/usr/bin/openlist", "version"); !strings.Contains(b, t.Want) {
					t.Fatalf("version in the container: %s", b)
				}
			}
			read("first start")

			var list struct {
				Content []struct{ Name, Thumb string }
			}
			if c := api("POST", "/api/fs/list", map[string]any{"path": "/disk/dir", "password": "", "page": 1, "per_page": 50}, &list); c != 200 || len(list.Content) != 3 {
				t.Fatalf("list the folder: %d %v", c, list)
			}
			seen := 0
			for _, f := range list.Content {
				if f.Thumb == "" {
					continue
				}
				i := strings.Index(f.Thumb, "/d/")
				if i < 0 {
					t.Fatalf("the thumbnail of %s is at %s", f.Name, f.Thumb)
				}
				c, b := Get(base + f.Thumb[i:])
				if f.Name == "ok.png" {
					if img, _, err := image.Decode(strings.NewReader(b)); err != nil || img.Bounds().Dx() >= 400 {
						t.Fatalf("the thumbnail of ok.png: %d %v", c, err)
					}
				}
				seen++
			}
			if seen != 2 {
				t.Fatalf("%d thumbnails, want 2: %v", seen, list)
			}
			time.Sleep(time.Second)
			if s := t.Docker("inspect", "-f", "{{.State.Running}} {{.RestartCount}}", name); s != "true 0" {
				t.Fatalf("the crafted picture stopped the server: %s\n%s", s, t.Logs(name))
			}
			token = ""
			if c := api("POST", "/api/fs/list", map[string]any{"path": "/disk/dir"}, nil); c == 200 {
				t.Fatalf("a stranger lists the folder")
			}

			t.Docker("restart", name)
			up()
			t.waitFor(30, time.Second, name, "the storage did not come back", func() bool { c, _ := DoH("GET", base+"/dav/disk/dir/a.txt", "", basic); return c == 200 })
			read("after a restart")
			if strings.Contains(t.Logs(name), pw) {
				t.Fatalf("the admin password is in the log")
			}

			// last, because it locks this address for five minutes
			code := 0
			for i := 0; i < 7; i++ {
				_, b := DoH("POST", base+"/api/auth/login", `{"username":"admin","password":"guess"}`, map[string]string{"Content-Type": "application/json", "X-Forwarded-For": fmt.Sprintf("203.0.113.%d", i)})
				var r struct{ Code int }
				_ = json.Unmarshal([]byte(b), &r)
				code = r.Code
			}
			if code != 429 {
				t.Fatalf("seven wrong passwords with new addresses in X-Forwarded-For: %d, want 429", code)
			}
			docker("rm", "-f", name)
		}

		round("sqlite")
		network, pg := t.Name("net"), t.Name("pg")
		t.Docker("network", "create", network)
		t.Cleanup(func() { docker("network", "rm", network) })
		t.Cleanup(func() { docker("rm", "-f", pg) })
		t.Docker("run", "-d", "--name", pg, "--network", network, "-e", "POSTGRES_PASSWORD=pw", "-e", "POSTGRES_USER=openlist", "-e", "POSTGRES_DB=files", leantimePostgres)
		t.waitFor(60, time.Second, pg, "postgres never accepted a query", func() bool {
			_, err := docker("exec", "-e", "PGPASSWORD=pw", pg, "psql", "-h", "127.0.0.1", "-U", "openlist", "-d", "files", "-tAc", "select 1")
			return err == nil
		})
		round("postgres", "--network", network, "-e", "OPENLIST_DB_TYPE=postgres", "-e", "OPENLIST_DB_HOST="+pg, "-e", "OPENLIST_DB_PORT=5432",
			"-e", "OPENLIST_DB_USER=openlist", "-e", "OPENLIST_DB_PASS=pw", "-e", "OPENLIST_DB_NAME=files", "-e", "OPENLIST_DB_SSL_MODE=disable")
		if n := t.Docker("exec", "-e", "PGPASSWORD=pw", pg, "psql", "-h", "127.0.0.1", "-U", "openlist", "-d", "files", "-tAc", "select count(*) from x_storages"); strings.TrimSpace(n) != "1" {
			t.Fatalf("storages in PostgreSQL: %s", n)
		}
		t.Logf("smoke test passed (openlist %s: no start without a password, password not logged, web setup closed, web app, files over WebDAV and thumbnails kept across a restart, strangers refused, sign-in lock holds against a forged address, crafted picture with the server up; SQLite and PostgreSQL; user %s)", t.Want, u)
	})
}
