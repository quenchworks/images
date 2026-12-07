package smoke

import (
	"io"
	"net/http"
	"strings"
	"time"
)

// gcAPI sends one GoatCounter API request for the smoke site and returns the status and body.
func gcAPI(method, url, token, body string) (int, string) {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		return 0, err.Error()
	}
	req.Host = "stats.smoke.test"
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

// gcInit is the charts' init script (charts/quench/goatcounter): create the site and its superuser on
// the first start, then keep the password in step with the Secret.
const gcInit = `set -e
goatcounter db show site -find "$GC_VHOST" >/dev/null 2>&1 ||
  goatcounter db create site -createdb -vhost "$GC_VHOST" -user.email "$GC_EMAIL" -user.password "$GC_PASSWORD"
goatcounter db update user -find "$GC_EMAIL" -password "$GC_PASSWORD"`

func init() {
	// On a read-only rootfs with goatcounter-data on a volume: `db create site` makes the database, a site
	// and its user; an API token from `db create apitoken` is accepted and a wrong one refused; a pageview
	// sent to /api/v0/count is aggregated into hit_counts; the data survives a restart.
	register("goatcounter", func(t *T) {
		const base = "http://127.0.0.1:18089"
		u := t.User("1001")
		t.Contains(t.RunAny("version"), "version=v"+t.Want, "goatcounter version")
		vol := t.Name("data")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", vol) })
		flags := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/home/goatcounter/goatcounter-data"}
		cli := func(args ...string) string {
			out, rc := t.RunCode(flags, args...)
			if rc != 0 {
				t.Fatalf("goatcounter %s failed (%d):\n%s", strings.Join(args, " "), rc, out)
			}
			return out
		}
		// the chart's init script, run twice: the second run must find the site and only reset the password
		for i := 0; i < 2; i++ {
			env := []string{"-e", "GC_VHOST=stats.smoke.test", "-e", "GC_EMAIL=smoke@quench.test", "-e", "GC_PASSWORD=Smoke-Pass-2026", "--entrypoint", "/bin/sh"}
			if out, rc := t.RunCode(append(append([]string{}, flags...), env...), "-c", gcInit); rc != 0 {
				t.Fatalf("init script run %d failed (%d):\n%s", i+1, rc, out)
			}
		}
		t.Contains(cli("db", "query", "select count(*) as n from sites"), "\n1", "one site after two init runs")
		cli("db", "create", "apitoken", "-user", "1", "-name", "smoke", "-perm", "count")
		token := ""
		for _, l := range strings.Split(cli("db", "query", "select token from api_tokens"), "\n") {
			if l = strings.TrimSpace(l); l != "" && l != "token" {
				token = l
			}
		}
		if token == "" {
			t.Fatalf("no API token in the database")
		}
		start := func(name string) {
			t.Start(name, append(flags, "-p", "127.0.0.1:18089:8080"))
			t.waitCode(base+"/", 60, time.Second, name, 200, 400, 404)
		}
		name := t.Name("")
		start(name)
		if c, _ := gcAPI("GET", base+"/api/v0/me", "not-a-token", ""); c != http.StatusUnauthorized {
			t.Fatalf("a wrong token was not refused (%d)", c)
		}
		if c, b := gcAPI("GET", base+"/api/v0/me", token, ""); c != http.StatusOK {
			t.Fatalf("/api/v0/me with the token: %d %s", c, b)
		}
		hit := `{"no_sessions":true,"hits":[{"path":"/quench-smoke","ip":"192.0.2.7","user_agent":"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"}]}`
		if c, b := gcAPI("POST", base+"/api/v0/count", token, hit); c != http.StatusAccepted {
			t.Fatalf("/api/v0/count: %d %s", c, b)
		}
		const q = "select p.path, c.total from hit_counts c join paths p using (path_id)"
		t.waitFor(45, 2*time.Second, name, "the pageview never reached hit_counts", func() bool {
			return strings.Contains(cli("db", "query", q), "/quench-smoke")
		})
		docker("rm", "-f", name)
		start(t.Name("again"))
		t.Contains(cli("db", "query", q), "/quench-smoke", "hit_counts after a restart")
		if c, _ := gcAPI("GET", base+"/api/v0/me", token, ""); c != http.StatusOK {
			t.Fatalf("the token stopped working after a restart (%d)", c)
		}
		t.Logf("smoke test passed (goatcounter %s: read-only boot, site + superuser from the chart's init script (run twice), API token from the CLI, wrong token refused, a pageview counted into hit_counts and kept across a restart; user %s)", t.Want, u)
	})
}
