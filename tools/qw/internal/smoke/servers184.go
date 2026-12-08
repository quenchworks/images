package smoke

import (
	"io"
	"net/http"
	"strings"
	"time"
)

func init() {
	// Against our PostgreSQL, read-only root, nonroot, backend and frontend behind the launcher's proxy on one port: the backend
	// migrates and reports the tag through GraphQL, the frontend serves the app, a user registers, a wrong password
	// is refused, the right one returns an API key that reads the user's details.
	register("ryot", func(t *T) {
		const base = "http://127.0.0.1:18186"
		const pw = "Smoke-Ryot-2026"
		u := t.User("1001")
		net, db := t.Name("net"), t.Name("db")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db",
			"-e", "POSTGRES_PASSWORD="+pw, "-e", "POSTGRES_DB=ryot", envOr("POSTGRES_IMAGE", "ghcr.io/quenchworks/images/postgresql:18.6"))
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.waitFor(60, 2*time.Second, db, "postgres never answered", func() bool {
			_, err := docker("exec", db, "pg_isready", "-h", "127.0.0.1", "-U", "postgres")
			return err == nil
		})
		name := t.Name("")
		t.Start(name, []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-p", "127.0.0.1:18186:8000",
			"-e", "DATABASE_URL=postgres://postgres:" + pw + "@db:5432/ryot", "-e", "SESSION_SECRET=smoke-ryot-session-0123456789",
			"-e", "DISABLE_TELEMETRY=true", "-e", "SERVER_ADMIN_ACCESS_TOKEN=smoke-ryot-admin-0123456789"})
		gql := func(auth, q string) (int, string) {
			req, _ := http.NewRequest("POST", base+"/backend/graphql", strings.NewReader(q))
			req.Header.Set("content-type", "application/json")
			if auth != "" {
				req.Header.Set("authorization", "Bearer "+auth)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return 0, err.Error()
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, string(b)
		}
		t.waitFor(180, 2*time.Second, name, "the backend never answered through the proxy", func() bool {
			if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
				t.Fatalf("ryot exited\n%s", t.Logs(name))
			}
			c, body := gql("", `{"query":"{ coreDetails { version } }"}`)
			return c == 200 && strings.Contains(body, `"version":"v`+t.Want+`"`)
		})
		t.waitFor(60, 2*time.Second, name, "the frontend never served the app", func() bool {
			c, body := Get(base + "/auth")
			return c == 200 && strings.Contains(body, "<html")
		})
		cred := `{password: {username: \"smoke\", password: \"%s\"}}`
		reg := `{"query":"mutation { registerUser(input: {data: ` + strings.Replace(cred, "%s", pw, 1) + `}) { __typename ... on StringIdObject { id } ... on RegisterError { error } } }"}`
		if c, body := gql("", reg); c != 200 || !strings.Contains(body, "StringIdObject") {
			t.Fatalf("registerUser: %d %.300s", c, body)
		}
		login := func(p string) string {
			_, body := gql("", `{"query":"mutation { loginUser(input: `+strings.Replace(cred, "%s", p, 1)+`) { __typename ... on ApiKeyResponse { apiKey } ... on LoginError { error } } }"}`)
			return body
		}
		if body := login("wrong-password-1"); !strings.Contains(body, "LoginError") {
			t.Fatalf("a wrong password was not refused: %.300s", body)
		}
		body := login(pw)
		i := strings.Index(body, `"apiKey":"`)
		if i < 0 {
			t.Fatalf("login: %.300s", body)
		}
		key := body[i+len(`"apiKey":"`):]
		key = key[:strings.Index(key, `"`)]
		if c, body := gql(key, `{"query":"{ userDetails { __typename ... on UserDetails { name } } }"}`); c != 200 || !strings.Contains(body, `"name":"smoke"`) {
			t.Fatalf("userDetails with the API key: %d %.300s", c, body)
		}
		t.Logf("smoke test passed (ryot %s: read-only boot on PostgreSQL behind the proxy, version via GraphQL, app served, register, wrong password refused, API key reads the user; user %s)", t.Want, u)
	})
}
