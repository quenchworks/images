package smoke

import (
	"regexp"
	"strings"
	"time"
)

var passboltFingerprint = regexp.MustCompile(`"fingerprint":"([0-9A-F]{40})"`)

func init() {
	register("passbolt", func(t *T) {
		const db = "ghcr.io/quenchworks/images/mariadb@sha256:394b66879fa725ea4ab27d7b3beb6e556fcf0ee853241800d6eebf4ff7e7958d"
		const u = "http://127.0.0.1:18085"
		t.User("1001")
		ver := strings.TrimSpace(t.RunEntry("/usr/bin/php", "-r", `echo (include "/var/www/passbolt/config/version.php")["passbolt"]["version"];`))
		t.Logf("passbolt %s", ver)
		if t.Want != "" && ver != t.Want {
			t.Fatalf("expected %s", t.Want)
		}
		t.Contains(t.RunEntry("/usr/bin/php", "-m"), "gnupg", "PECL gnupg loaded")

		net_, dbn, app, pw, data := t.Name("net"), t.Name("db"), t.Name(""), t.Name("dbpw"), t.Name("data")
		t.Docker("network", "create", net_)
		t.Cleanup(func() { docker("network", "rm", net_) })
		t.Cleanup(func() { docker("volume", "rm", data) })
		t.Docker("run", "-d", "--name", dbn, "--network", net_, "--network-alias", "db", "-e", "MARIADB_ROOT_PASSWORD="+pw,
			"-e", "MARIADB_DATABASE=passbolt", "-e", "MARIADB_USER=passbolt", "-e", "MARIADB_PASSWORD="+pw, db)
		t.Cleanup(func() { docker("rm", "-f", dbn) })
		t.waitFor(60, time.Second, dbn, "mariadb never ready", func() bool {
			_, err := docker("exec", dbn, "mariadb", "-upassbolt", "-p"+pw, "-e", "select 1", "passbolt")
			return err == nil
		})

		// Returns the server key fingerprint /auth/verify.json serves: that call goes through the
		// gnupg extension and the keyring the entrypoint imported.
		start := func() string {
			t.Start(app, []string{"--network", net_, "--read-only", "--tmpfs", "/tmp:uid=1001,gid=1001,mode=1777",
				"-v", data + ":/var/lib/passbolt", "-e", "APP_FULL_BASE_URL=" + u,
				"-e", "DATASOURCES_DEFAULT_HOST=db", "-e", "DATASOURCES_DEFAULT_DATABASE=passbolt",
				"-e", "DATASOURCES_DEFAULT_USERNAME=passbolt", "-e", "DATASOURCES_DEFAULT_PASSWORD=" + pw,
				"-e", "PASSBOLT_KEY_EMAIL=smoke@example.com", "-p", "127.0.0.1:18085:8080"})
			t.waitFor(180, time.Second, app, "/healthcheck/status.json never OK", func() bool {
				_, b := Get(u + "/healthcheck/status.json")
				return strings.Contains(b, `"body":"OK"`)
			})
			_, b := Get(u + "/auth/verify.json")
			m := passboltFingerprint.FindStringSubmatch(b)
			if m == nil {
				t.Fatalf("no server key fingerprint on /auth/verify.json:\n%s\n%s", b, t.Logs(app))
			}
			return m[1]
		}

		fp := start()
		out, err := docker("exec", app, "/var/www/passbolt/bin/cake", "passbolt", "register_user",
			"-u", "admin@example.com", "-f", "Smoke", "-l", "Admin", "-r", "admin")
		if err != nil || !strings.Contains(out, u+"/setup/") {
			t.Fatalf("register_user did not return a setup link: %v\n%s", err, out)
		}
		t.Logf("  installed, server key %s, admin registered", fp[:16])

		docker("rm", "-f", app)
		if again := start(); again != fp {
			t.Fatalf("server key changed across a restart: %s then %s", fp, again)
		}
		t.Logf("  restarted on the same volume: migrated, same server key")
	})
}
