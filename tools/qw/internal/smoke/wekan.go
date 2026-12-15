package smoke

import (
	"encoding/json"
	"strings"
	"time"
)

func init() {
	// Against the catalog's MongoDB on a read-only root with a data volume: the UI loads, the REST
	// API registers a user, signs in with the password (a wrong one is refused), creates a board and
	// lists it. A restart keeps the user and the board.
	register("wekan", func(t *T) {
		const base = "http://127.0.0.1:18094"
		const mongo = "ghcr.io/quenchworks/images/mongodb@sha256:215207295f567c3356704d097b6c6c7ecdcea688c1dc8116476085caf15fbfa4" // 8.0.40
		t.User("1001")
		ver := strings.TrimSpace(t.RunEntry("/usr/bin/node", "-p", `require("/usr/share/wekan/launcher-release.json").version`))
		t.Logf("wekan %s", ver)
		if t.Want != "" && ver != t.Want {
			t.Fatalf("expected %s", t.Want)
		}

		net, db, app, data := t.Name("net"), t.Name("db"), t.Name(""), t.Name("data")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db", mongo)
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Docker("volume", "create", data)
		t.Cleanup(func() { docker("volume", "rm", "-f", data) })
		start := func() {
			t.Start(app, []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", data + ":/data",
				"-p", "127.0.0.1:18094:8080", "-e", "MONGO_URL=mongodb://db:27017/wekan", "-e", "ROOT_URL=" + base})
			t.waitFor(180, time.Second, app, "the UI never loaded", func() bool {
				c, b := Get(base + "/")
				return c == 200 && strings.Contains(b, "<title>Wekan</title>")
			})
		}
		start()

		type auth struct {
			ID    string `json:"id"`
			Token string `json:"token"`
		}
		post := func(path, body, token string) (int, string) {
			h := map[string]string{"Content-Type": "application/json"}
			if token != "" {
				h["Authorization"] = "Bearer " + token
			}
			c, b, _ := psiDo("POST", base+path, body, h)
			return c, b
		}
		login := func(pw string) auth {
			var a auth
			_, b := post("/users/login", `{"username":"smoke","password":"`+pw+`"}`, "")
			_ = json.Unmarshal([]byte(b), &a)
			return a
		}
		boards := func(a auth) string {
			_, b, _ := psiDo("GET", base+"/api/users/"+a.ID+"/boards", "", map[string]string{"Authorization": "Bearer " + a.Token})
			return b
		}

		c, b := post("/users/register", `{"username":"smoke","password":"Smoke-Wekan-2026!","email":"smoke@example.com"}`, "")
		if c != 200 || !strings.Contains(b, `"token"`) {
			t.Fatalf("register: %d %s\n%s", c, b, t.Logs(app))
		}
		if a := login("wrong-password"); a.Token != "" {
			t.Fatalf("a wrong password signed in")
		}
		a := login("Smoke-Wekan-2026!")
		if a.Token == "" {
			t.Fatalf("the registered user could not sign in\n%s", t.Logs(app))
		}
		c, b = post("/api/boards", `{"title":"Smoke Board","owner":"`+a.ID+`"}`, a.Token)
		if c != 200 || !strings.Contains(b, `"_id"`) {
			t.Fatalf("create board: %d %s", c, b)
		}
		t.Contains(boards(a), `"title":"Smoke Board"`, "the board is listed")

		t.Docker("rm", "-f", app)
		start()
		a = login("Smoke-Wekan-2026!")
		if a.Token == "" {
			t.Fatalf("the user did not survive a restart")
		}
		t.Contains(boards(a), `"title":"Smoke Board"`, "the board survives a restart")
	})
}
