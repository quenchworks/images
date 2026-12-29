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
	// Against PostgreSQL and Redis on a read-only rootfs: no start without an encryption key, the schema and the first
	// admin from the environment, then a whole live chat: a visitor writes and uploads pictures, the agent sees it and
	// answers, the visitor gets the answer. The crafted picture of CVE-2023-36308 must not stop the server.
	register("libredesk", func(t *T) {
		const base, pw = "http://127.0.0.1:19006", "Smoke-Admin-2026"
		u := t.User("1001")
		t.Contains(t.RunAny("--version"), t.Want, "libredesk --version")
		network, pg, rd, name := t.Name("net"), t.Name("pg"), t.Name("redis"), t.Name("")
		t.Docker("network", "create", network)
		t.Cleanup(func() { docker("network", "rm", network) })
		t.Cleanup(func() { docker("rm", "-f", pg, rd) })
		t.Docker("run", "-d", "--name", pg, "--network", network, "-e", "POSTGRES_PASSWORD=pw", "-e", "POSTGRES_DB=libredesk",
			envOr("PG_IMAGE", "ghcr.io/quenchworks/images/postgresql:18.6"))
		t.Docker("run", "-d", "--name", rd, "--network", network, "redis:8-alpine")
		t.waitFor(60, time.Second, pg, "postgres never accepted a query", func() bool {
			_, err := docker("exec", "-e", "PGPASSWORD=pw", pg, "psql", "-h", "127.0.0.1", "-U", "postgres", "-d", "libredesk", "-tAc", "select 1")
			return err == nil
		})
		env := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", network, "-e", "LIBREDESK_DB__HOST=" + pg,
			"-e", "LIBREDESK_DB__USER=postgres", "-e", "LIBREDESK_DB__PASSWORD=pw", "-e", "LIBREDESK_REDIS__ADDRESS=" + rd + ":6379"}
		const conf = "--config=/etc/libredesk/config.toml"
		noKey := append([]string{}, env...)
		env = append(env, "-e", "LIBREDESK_APP__ENCRYPTION_KEY=0123456789abcdef0123456789abcdef")
		for _, a := range [][]string{{conf, "--install", "--idempotent-install", "--yes"}, {conf, "--install", "--idempotent-install", "--yes"}, {conf, "--upgrade", "--yes"}} {
			if out, err := t.RunFlags(append(append([]string{}, env...), "-e", "LIBREDESK_SYSTEM_USER_PASSWORD="+pw), a...); err != nil {
				t.Fatalf("libredesk %v: %v\n%s", a, err, out)
			}
		}
		if out, err := t.RunFlags(noKey, conf); err == nil || strings.Contains(out, "tables are missing") {
			t.Fatalf("it starts without an encryption key: %v\n%s", err, out)
		}
		t.Start(name, append(env, "--tmpfs", "/libredesk/uploads:rw,uid=1001,gid=1001", "-p", "127.0.0.1:19006:9000"))
		t.waitFor(60, time.Second, name, "/health never answered 200", func() bool { c, _ := Get(base + "/health"); return c == 200 })

		_, page := Get(base + "/")
		js := t.Match(page, `/assets/[A-Za-z0-9_.-]+\.js`, "the web app's script")
		if c, b := Get(base + js); c != 200 || len(b) < 1<<16 {
			t.Fatalf("the web app's script: %d with %d bytes", c, len(b))
		}
		if c, b := Get(base + "/widget.js"); c != 200 || !strings.Contains(b, "ibredesk") {
			t.Fatalf("widget.js: %d", c)
		}

		// send does a request and returns the "data" of the answer.
		send := func(method, path string, hdr map[string]string, body any, into any) {
			b, _ := json.Marshal(body)
			c, out := DoH(method, base+path, string(b), hdr)
			var env struct{ Data json.RawMessage }
			if c != 200 || json.Unmarshal([]byte(out), &env) != nil || (into != nil && json.Unmarshal(env.Data, into) != nil) {
				t.Fatalf("%s %s: %d %.400s\n%s", method, path, c, out, t.Logs(name))
			}
		}
		if c, _ := DoH("POST", base+"/api/v1/auth/login", `{"email":"System","password":"wrong"}`, map[string]string{"Content-Type": "application/json"}); c == 200 {
			t.Fatalf("a wrong password signs in")
		}
		req, _ := http.NewRequest("POST", base+"/api/v1/auth/login", strings.NewReader(`{"email":"System","password":"`+pw+`"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("sign-in: %v %v\n%s", resp, err, t.Logs(name))
		}
		resp.Body.Close()
		agent := map[string]string{"Content-Type": "application/json"}
		for _, ck := range resp.Cookies() { // secure cookies: a client drops them on plain HTTP
			agent["Cookie"] += ck.Name + "=" + ck.Value + "; "
			if ck.Name == "csrf_token" {
				agent["X-CSRFTOKEN"] = ck.Value
			}
		}

		look := json.RawMessage(`{"colors":{"primary":"#112233"},"launcher":{"color":"#112233"},"home_screen":{"header_text_color":"black","background":{"type":"solid","color":"#ffffff"}}}`)
		var inbox struct{ UUID string }
		send("POST", "/api/v1/inboxes", agent, map[string]any{"name": "Shop", "channel": "livechat", "enabled": true, "from": "Shop <shop@example.com>",
			"config": map[string]any{"brand_name": "Shop", "theme": "light", "branding": map[string]any{"light": look, "dark": look},
				"launcher":         json.RawMessage(`{"position":"right","spacing":{"side":20,"bottom":20}}`),
				"session_duration": "24h", "features": map[string]bool{"file_upload": true},
				"visitors": map[string]any{"allow_start_conversation": true}, "users": map[string]any{"allow_start_conversation": true}}}, &inbox)
		visitor := map[string]string{"Content-Type": "application/json", "X-Libredesk-Inbox-ID": inbox.UUID}
		var chat struct {
			Token        string `json:"session_token"`
			Conversation struct{ UUID string }
		}
		send("POST", "/api/v1/widget/chat/conversations/init", visitor, map[string]any{"message": "Where is my order quench-42?"}, &chat)
		visitor["Authorization"] = "Bearer " + chat.Token

		upload := func(fname string, b []byte) (int, string) {
			var body bytes.Buffer
			mw := multipart.NewWriter(&body)
			mw.WriteField("conversation_uuid", chat.Conversation.UUID)
			fw, _ := mw.CreateFormFile("files", fname)
			fw.Write(b)
			mw.Close()
			req, _ := http.NewRequest("POST", base+"/api/v1/widget/media/upload", &body)
			for k, v := range visitor {
				req.Header.Set(k, v)
			}
			req.Header.Set("Content-Type", mw.FormDataContentType())
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return 0, err.Error()
			}
			defer resp.Body.Close()
			rb, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, string(rb)
		}
		var good bytes.Buffer
		png.Encode(&good, image.NewNRGBA(image.Rect(0, 0, 40, 30)))
		if c, b := upload("good.png", good.Bytes()); c != 200 {
			t.Fatalf("a visitor's PNG: %d %s\n%s", c, b, t.Logs(name))
		}
		crafted, _ := upload("evil.png", paletteOverflowBMP())
		time.Sleep(2 * time.Second)
		if c, _ := Get(base + "/health"); c != 200 || t.Docker("inspect", "-f", "{{.State.Running}} {{.RestartCount}}", name) != "true 0" {
			t.Fatalf("the crafted picture stopped the server\n%s", t.Logs(name))
		}

		conv := "/api/v1/conversations/" + chat.Conversation.UUID + "/messages"
		var raw json.RawMessage
		send("GET", conv, agent, nil, &raw)
		t.Contains(string(raw), "quench-42", "the agent does not see the visitor's message")
		send("POST", conv, agent, map[string]any{"message": "It left <b>this morning</b>.", "sender_type": "agent"}, nil)
		t.waitFor(30, time.Second, name, "the visitor does not get the answer", func() bool {
			_, b := DoH("GET", base+"/api/v1/widget/chat/conversations/"+chat.Conversation.UUID, "", visitor)
			return strings.Contains(b, "this morning")
		})
		t.Logf("smoke test passed (libredesk %s: no start without a key, schema and admin from the environment, web app and widget, a live chat with a picture in both directions, crafted picture (HTTP %d) with the server up; user %s)", t.Want, crafted, u)
	})
}
