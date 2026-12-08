package smoke

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func init() {
	// Against our MySQL 8.4 and Valkey, read-only root, nonroot: the deploy steps (createdb, migrate,
	// sandbox:migrate, seed, permissions) run as one-shot containers of the image, php has the GEOS
	// extension, the web container answers the API root through nginx + php-fpm, the instance asks to
	// be onboarded, the first account is created (and gets a token), and afterwards onboarding is over.
	register("fleetbase-api", func(t *T) {
		const base = "http://127.0.0.1:18181"
		const pw = "Smoke-Fleetbase-2026"
		u := t.User("1001")
		net, db, kv := t.Name("net"), t.Name("db"), t.Name("kv")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		t.Docker("run", "-d", "--name", db, "--network", net, "--network-alias", "db",
			"-e", "MYSQL_ROOT_PASSWORD="+pw, "-e", "MYSQL_DATABASE=fleetbase", envOr("MYSQL_IMAGE", "ghcr.io/quenchworks/images/mysql:8.4.13"))
		t.Cleanup(func() { docker("rm", "-f", db) })
		t.Docker("run", "-d", "--name", kv, "--network", net, "--network-alias", "kv",
			envOr("VALKEY_IMAGE", "ghcr.io/quenchworks/images/valkey:9.1.4"), "--requirepass", pw)
		t.Cleanup(func() { docker("rm", "-f", kv) })
		t.waitFor(90, 2*time.Second, db, "mysql never answered", func() bool {
			// first start runs a temporary server (network on) and stops it before PID 1 execs the real one,
			// so a ping alone can land in the gap: wait for mysqld as PID 1
			comm, _ := docker("exec", db, "cat", "/proc/1/comm")
			_, err := docker("exec", db, "mysqladmin", "--protocol=tcp", "-h127.0.0.1", "-uroot", "-p"+pw, "ping")
			return strings.TrimSpace(comm) == "mysqld" && err == nil
		})
		vol := t.Name("storage")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		flags := []string{"--network", net, "--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/fleetbase/api/storage",
			"-e", "APP_KEY=base64:c21va2UtZmxlZXRiYXNlLWtleS0wMTIzNDU2Nzg5YWI=", "-e", "APP_URL=" + base,
			"-e", "DATABASE_URL=mysql://root:" + pw + "@db/fleetbase", "-e", "REDIS_HOST=kv", "-e", "REDIS_PASSWORD=" + pw,
			"-e", "CACHE_DRIVER=redis", "-e", "CACHE_URL=tcp://:" + pw + "@kv:6379"}
		mods := t.RunEntry("/usr/bin/php", "-m")
		t.Contains(strings.ToLower(mods), "geos", "php modules")
		for _, step := range [][]string{{"mysql:createdb"}, {"migrate", "--force"}, {"sandbox:migrate", "--force"},
			{"fleetbase:seed"}, {"fleetbase:create-permissions"}} {
			out, err := t.RunFlags(flags, append([]string{"php", "artisan"}, step...)...)
			if err != nil {
				t.Fatalf("artisan %s: %v\n%s", step[0], err, out)
			}
			t.Logf("artisan %s ok", step[0])
		}
		name := t.Name("web")
		t.Start(name, append(flags, "-p", "127.0.0.1:18181:8000"))
		root := t.WaitHTTP(base+"/", 90, name)
		t.Contains(root, "Fleetbase API", "API root")
		cl := &http.Client{Timeout: 60 * time.Second, Transport: noKeepAlive()}
		call := func(method, path string, form url.Values) (int, map[string]any) {
			var body io.Reader
			if form != nil {
				body = strings.NewReader(form.Encode())
			}
			req, _ := http.NewRequest(method, base+path, body)
			req.Header.Set("Accept", "application/json")
			if form != nil {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			r, err := cl.Do(req)
			if err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			m := map[string]any{}
			if json.Unmarshal(b, &m) != nil {
				m["raw"] = string(b)
			}
			return r.StatusCode, m
		}
		if c, m := call("GET", "/int/v1/onboard/should-onboard", nil); c != 200 || m["should_onboard"] != true {
			t.Fatalf("fresh instance should-onboard: %d %v", c, m)
		}
		c, m := call("POST", "/int/v1/onboard/create-account", url.Values{"name": {"Smoke Admin"}, "email": {"admin@example.com"},
			"phone": {"+14155550123"}, "password": {"Qw-Smoke-Pass-7731!"}, "password_confirmation": {"Qw-Smoke-Pass-7731!"},
			"organization_name": {"Smoke Logistics"}})
		if c != 200 || m["token"] == nil {
			t.Fatalf("create-account: %d %v", c, m)
		}
		if c, m := call("GET", "/int/v1/onboard/should-onboard", nil); c != 200 || m["should_onboard"] != false {
			t.Fatalf("should-onboard after the first account: %d %v", c, m)
		}
		t.Logf("deploy steps, API root and first-account onboarding ok as uid %s", u)
	})
}
