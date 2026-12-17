package smoke

import (
	"bufio"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"
)

func init() {
	// Zammad: upstream's process split on a read-only rootfs. zammad-init migrates and seeds
	// PostgreSQL, then the rails server, websocket server, scheduler and nginx run as separate
	// containers, the way upstream's compose file and chart run them.
	register("zammad", func(t *T) {
		const b = "http://127.0.0.1:18080"
		u := t.User("1001")
		net_, pg, rd := t.Name("net"), t.Name("pg"), t.Name("redis")
		rails, ws, sched, web := t.Name("rails"), t.Name("ws"), t.Name("sched"), t.Name("nginx")
		t.Docker("network", "create", net_)
		t.Cleanup(func() { docker("network", "rm", net_) })
		t.Cleanup(func() { docker("rm", "-f", pg, rd, rails, ws, sched, web) })
		t.Docker("run", "-d", "--name", pg, "--network", net_, "-e", "POSTGRES_USER=zammad", "-e", "POSTGRES_PASSWORD=pw", "-e", "POSTGRES_DB=zammad_production", "postgres:17")
		t.Docker("run", "-d", "--name", rd, "--network", net_, "redis:7")
		t.waitFor(60, time.Second, pg, "postgres never ready", func() bool {
			_, err := docker("exec", pg, "psql", "-U", "zammad", "-d", "zammad_production", "-c", "select 1")
			return err == nil
		})
		flags := []string{"--network", net_, "--read-only", "--tmpfs", "/tmp:mode=1777,exec", "--tmpfs", "/opt/zammad/storage:uid=1001,gid=1001"}
		for _, e := range []string{"POSTGRESQL_HOST=" + pg, "POSTGRESQL_PASS=pw", "POSTGRESQL_DB_CREATE=false", "REDIS_URL=redis://" + rd + ":6379",
			"ELASTICSEARCH_ENABLED=false", "ZAMMAD_RAILSSERVER_HOST=" + rails, "ZAMMAD_WEBSOCKET_HOST=" + ws} {
			flags = append(flags, "-e", e)
		}
		if out, err := t.RunFlags(flags, "zammad-init"); err != nil {
			t.Fatalf("zammad-init failed:\n%s", out)
		}
		t.Start(rails, flags, "zammad-railsserver")
		t.Start(ws, flags, "zammad-websocket")
		t.Start(sched, flags, "zammad-scheduler")
		t.Start(web, append(flags, "-p", "127.0.0.1:18080:8080"), "zammad-nginx")
		t.waitFor(180, 2*time.Second, web, "Zammad never answered through nginx", func() bool { c, _ := Get(b + "/api/v1/getting_started"); return c == 200 })

		_, gs := Get(b + "/api/v1/getting_started")
		t.Contains(gs, `"setup_done":false`, "a fresh install reports the setup wizard")
		c, page := Get(b + "/")
		if c != 200 {
			t.Fatalf("/ through nginx answered %d", c)
		}
		// the compiled assets are served by nginx from the image
		asset := regexp.MustCompile(`/assets/[^"' ]+\.js`).FindString(page)
		if asset == "" {
			t.Fatalf("the start page references no compiled asset:\n%.600s", page)
		}
		if c, _ := Get(b + asset); c != 200 {
			t.Fatalf("asset %s answered %d", asset, c)
		}
		// /ws reaches the websocket server: a plain GET is refused by it, not by nginx (502)
		// a WebSocket handshake through nginx (em-websocket drops any other request, which nginx
		// reports as 502). It boots Rails separately, so it may come up after the rails server.
		t.waitFor(120, 2*time.Second, ws, "no WebSocket handshake through nginx on /ws", func() bool {
			c, err := net.DialTimeout("tcp", "127.0.0.1:18080", 5*time.Second)
			if err != nil {
				return false
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(10 * time.Second))
			fmt.Fprint(c, "GET /ws HTTP/1.1\r\nHost: 127.0.0.1:18080\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
				"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")
			line, _ := bufio.NewReader(c).ReadString('\n')
			return strings.Contains(line, " 101 ")
		})

		v, err := t.RunFlags(flags, "bundle", "exec", "rails", "r", `puts Version.get; puts User.count; require "rszr"; puts "rszr #{Rszr::VERSION}"`)
		if err != nil {
			t.Fatalf("rails runner failed:\n%s", v)
		}
		ver := regexp.MustCompile(`(?m)^(\d+\.\d+\.\d+)\S*$`).FindStringSubmatch(v)
		if ver == nil || (t.Want != "" && ver[1] != t.Want) {
			t.Fatalf("expected Zammad %s, the runner printed:\n%s", t.Want, v)
		}
		t.Match(v, `(?m)^rszr \d`, "rszr loads imlib2")
		for _, n := range []string{rails, ws, sched, web} {
			if t.Docker("inspect", "-f", "{{.State.Running}}", n) != "true" {
				t.Fatalf("%s exited\n%s", n, t.Logs(n))
			}
		}
		t.Logf("smoke test passed (zammad %s, uid %s: init, rails, websocket, scheduler, nginx, assets)", ver[1], u)
	})
}
