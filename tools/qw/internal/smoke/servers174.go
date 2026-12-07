package smoke

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

func init() {
	// On a read-only rootfs with our postgresql: the start command writes the config and generates the signing key and
	// the secrets on the volume, an admin is registered through the shared-secret admin API (a wrong MAC is refused),
	// logs in with the password, creates a room, sends a message and reads it back. Open registration stays off. A
	// restart keeps the signing key (same key id), the first access token and the room history.
	register("synapse", func(t *T) {
		const base = "http://127.0.0.1:18174"
		const dbpw, pw, shared = "smoke-db-pass", "Smoke-Synapse-2026!", "smoke-registration-shared-secret"
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		pg := t.Name("pg")
		t.Cleanup(func() { docker("rm", "-f", pg) })
		t.Docker("run", "-d", "--name", pg, "--network", net, "-e", "POSTGRES_PASSWORD="+dbpw, "-e", "POSTGRES_DB=synapse", "ghcr.io/quenchworks/images/postgresql:18.7")
		t.waitCount(pg, "ready to accept connections", 2, 60)
		data := t.Name("data")
		t.Docker("volume", "create", data)
		t.Cleanup(func() { docker("volume", "rm", data) })
		env := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-p", "127.0.0.1:18174:8008",
			"-v", data + ":/var/lib/synapse",
			"-e", "SYNAPSE_SERVER_NAME=smoke.test", "-e", "SYNAPSE_DB_HOST=" + pg, "-e", "SYNAPSE_DB_USER=postgres",
			"-e", "SYNAPSE_DB_PASSWORD=" + dbpw, "-e", "SYNAPSE_DB_NAME=synapse", "-e", "SYNAPSE_REGISTRATION_SHARED_SECRET=" + shared}
		j := map[string]string{"Content-Type": "application/json"}
		keyID := func() string {
			c, b := Get(base + "/_matrix/key/v2/server")
			var k struct {
				ServerName string                     `json:"server_name"`
				VerifyKeys map[string]json.RawMessage `json:"verify_keys"`
			}
			if json.Unmarshal([]byte(b), &k); c != http.StatusOK || k.ServerName != "smoke.test" || len(k.VerifyKeys) != 1 {
				t.Fatalf("server keys: %d %s", c, b[:min(300, len(b))])
			}
			for id := range k.VerifyKeys {
				return id
			}
			return ""
		}
		up := func(name string) string {
			t.Start(name, env)
			if v := t.WaitHTTP(base+"/_matrix/federation/v1/version", 120, name); !strings.Contains(v, `"version":"`+t.Want+`"`) {
				t.Fatalf("version %s, want %s", v, t.Want)
			}
			return keyID()
		}
		name := t.Name("")
		key := up(name)
		register := func(user, secret string) (int, string) {
			_, b := Get(base + "/_synapse/admin/v1/register")
			var n struct{ Nonce string }
			json.Unmarshal([]byte(b), &n)
			if n.Nonce == "" {
				t.Fatalf("no registration nonce: %s", b[:min(300, len(b))])
			}
			m := hmac.New(sha1.New, []byte(secret))
			m.Write([]byte(n.Nonce + "\x00" + user + "\x00" + pw + "\x00admin"))
			body, _ := json.Marshal(map[string]any{"nonce": n.Nonce, "username": user, "password": pw, "admin": true, "mac": hex.EncodeToString(m.Sum(nil))})
			return DoH("POST", base+"/_synapse/admin/v1/register", string(body), j)
		}
		if c, _ := register("mallory", "not-the-secret"); c == http.StatusOK {
			t.Fatalf("registration with a wrong shared secret succeeded")
		}
		if c, b := register("admin", shared); c != http.StatusOK || !strings.Contains(b, `"@admin:smoke.test"`) {
			t.Fatalf("shared-secret registration: %d %s", c, b[:min(300, len(b))])
		}
		if c, b := DoH("POST", base+"/_matrix/client/v3/register", `{"username":"open","password":"x-open-registration-1"}`, j); c != http.StatusForbidden {
			t.Fatalf("open registration is not refused: %d %s", c, b[:min(300, len(b))])
		}
		login := func(pass string) (int, string) {
			body, _ := json.Marshal(map[string]any{"type": "m.login.password", "identifier": map[string]string{"type": "m.id.user", "user": "admin"}, "password": pass})
			c, b := DoH("POST", base+"/_matrix/client/v3/login", string(body), j)
			var r struct {
				AccessToken string `json:"access_token"`
			}
			json.Unmarshal([]byte(b), &r)
			return c, r.AccessToken
		}
		if c, tok := login("wrong-password"); c == http.StatusOK || tok != "" {
			t.Fatalf("a wrong password logs in (%d)", c)
		}
		c, tok := login(pw)
		if c != http.StatusOK || tok == "" {
			t.Fatalf("password login: %d\n%s", c, t.Logs(name))
		}
		auth := map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + tok}
		c, b := DoH("POST", base+"/_matrix/client/v3/createRoom", `{"name":"quench smoke"}`, auth)
		var room struct {
			RoomID string `json:"room_id"`
		}
		if json.Unmarshal([]byte(b), &room); c != http.StatusOK || room.RoomID == "" {
			t.Fatalf("createRoom: %d %s", c, b[:min(300, len(b))])
		}
		rooms := base + "/_matrix/client/v3/rooms/" + strings.ReplaceAll(room.RoomID, "!", "%21")
		if c, b := DoH("PUT", rooms+"/send/m.room.message/quench1", `{"msgtype":"m.text","body":"quench smoke message"}`, auth); c != http.StatusOK || !strings.Contains(b, "event_id") {
			t.Fatalf("send: %d %s", c, b[:min(300, len(b))])
		}
		read := func() {
			if c, b := DoH("GET", rooms+"/messages?dir=b&limit=20", "", auth); c != http.StatusOK || !strings.Contains(b, "quench smoke message") {
				t.Fatalf("messages: %d %s", c, b[:min(300, len(b))])
			}
		}
		read()
		docker("rm", "-f", name)
		if again := up(t.Name("again")); again != key {
			t.Fatalf("signing key changed across a restart: %s -> %s", key, again)
		}
		read()
		t.Logf("smoke test passed (synapse %s: read-only boot on PostgreSQL, admin registered with the shared secret and a wrong MAC refused, open registration off, password login and a wrong password refused, room created and a message sent and read, signing key %s, token and history kept across a restart; user %s)", t.Want, key, u)
	})
}
