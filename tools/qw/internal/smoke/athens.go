package smoke

import (
	"strings"
	"time"
)

func init() {
	// On a read-only root: the stamped version, the go command and git it fetches with, then a real module
	// fetched from its origin (GOPROXY=direct, so through git) and served back as .info, .mod and the list.
	register("athens", func(t *T) {
		t.User("1001")
		if v := t.RunEntry("/usr/bin/athens-proxy", "-version"); t.Want != "" && !strings.Contains(v, "v"+t.Want) {
			t.Fatalf("athens-proxy -version = %q, want v%s", v, t.Want)
		}
		if v := t.RunEntry("/usr/bin/go", "version"); !strings.HasPrefix(v, "go version go1.") {
			t.Fatalf("go version = %q", v)
		}
		if v := t.RunEntry("/usr/bin/git", "--version"); !strings.HasPrefix(v, "git version") {
			t.Fatalf("git --version = %q", v)
		}

		app := t.Name("")
		t.Start(app, []string{"--read-only", "--tmpfs", "/tmp", "--tmpfs", "/var/lib/athens/storage:uid=1001,gid=1001",
			"-e", "ATHENS_LOG_LEVEL=info", "-p", "127.0.0.1:19300:3000"})
		const base = "http://127.0.0.1:19300"
		t.waitFor(60, time.Second, app, "/healthz never answered", func() bool { c, _ := Get(base + "/healthz"); return c == 200 })
		// the first request downloads the module with go and git; later ones come from the disk cache
		t.waitFor(20, 3*time.Second, app, "rsc.io/quote v1.5.2 never fetched", func() bool {
			c, b := Get(base + "/rsc.io/quote/@v/v1.5.2.info")
			return c == 200 && strings.Contains(b, `"Version":"v1.5.2"`)
		})
		if c, b := Get(base + "/rsc.io/quote/@v/v1.5.2.mod"); c != 200 || !strings.Contains(b, "rsc.io/sampler") {
			t.Fatalf(".mod: %d %s", c, b)
		}
		if c, b := Get(base + "/rsc.io/quote/@v/list"); c != 200 || !strings.Contains(b, "v1.5.2") {
			t.Fatalf("list: %d %s", c, b)
		}
	})
}
