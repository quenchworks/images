package smoke

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// onePagePDF returns a minimal valid one-page PDF (a filled square), with a correct xref table.
func onePagePDF() []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R /Resources << >> >>",
	}
	content := "50 50 100 100 re f\n"
	objs = append(objs, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content))
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return []byte(b.String())
}

func init() {
	// Read-only root, nonroot, config on a named volume: first start seeds appsettings.json into the empty volume,
	// runs the migrations, serves the web UI, registers the admin, scans a library holding a one-page PDF and
	// renders that page (Docnet over the swapped-in pdfium, then libvips), reports the image's version, and still
	// knows the admin after a restart on the same volume.
	register("kavita", func(t *T) {
		const base = "http://127.0.0.1:18194"
		u := t.User("1001")
		vol := t.Name("config")
		t.Docker("volume", "create", vol)
		t.Cleanup(func() { docker("volume", "rm", "-f", vol) })
		books := t.TempDir()
		if err := os.MkdirAll(filepath.Join(books, "Smoke"), 0o755); err != nil {
			t.Fatalf("books dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(books, "Smoke", "Smoke.pdf"), onePagePDF(), 0o644); err != nil {
			t.Fatalf("pdf: %v", err)
		}
		start := func(name string) {
			t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "-v", vol + ":/kavita/config",
				"-v", books + ":/books:ro", "-p", "127.0.0.1:18194:5000"})
			t.waitFor(120, time.Second, name, "the API never answered", func() bool {
				if t.Docker("inspect", "-f", "{{.State.Running}}", name) != "true" {
					t.Fatalf("kavita exited\n%s", t.Logs(name))
				}
				c, _ := Get(base + "/api/health")
				return c == 200
			})
		}
		first := t.Name("1")
		start(first)
		if c, body := Get(base + "/"); c != 200 || !strings.Contains(body, "<app-root") {
			t.Fatalf("web UI: %d %.300s", c, body)
		}
		c, body := Post(base+"/api/account/register", "application/json",
			`{"username":"quench","email":"smoke@example.com","password":"Quench-Smoke-1"}`)
		if c != 200 {
			t.Fatalf("register admin: %d %.300s\n%s", c, body, t.Logs(first))
		}
		var user struct{ Token, ApiKey string }
		if err := json.Unmarshal([]byte(body), &user); err != nil || user.Token == "" || user.ApiKey == "" {
			t.Fatalf("register admin: no token/apiKey in %.300s", body)
		}
		auth := map[string]string{"Authorization": "Bearer " + user.Token, "Content-Type": "application/json"}
		_, info := DoH("GET", base+"/api/server/server-info-slim", "", auth)
		t.Contains(info, t.Want, "server version")
		lib := `{"id":0,"name":"Smoke","type":2,"folders":["/books"],"folderWatchMode":0,"metadataProvider":2,"includeInDashboard":true,` +
			`"includeInSearch":true,"manageCollections":false,"manageReadingLists":false,"allowScrobbling":false,` +
			`"allowMetadataMatching":false,"enableMetadata":false,"removePrefixForSortName":false,` +
			`"inheritWebLinksFromFirstChapter":false,"fileGroupTypes":[3],"excludePatterns":[]}`
		if c, body := DoH("POST", base+"/api/library/create", lib, auth); c != 200 {
			t.Fatalf("create library: %d %.300s\n%s", c, body, t.Logs(first))
		}
		// creating a library queues its scan; chapter 1 is the PDF once the scan lands
		t.waitFor(120, time.Second, first, "the PDF chapter never appeared", func() bool {
			c, body := DoH("GET", base+"/api/reader/chapter-info?chapterId=1&extractPdf=true", "", auth)
			return c == 200 && strings.Contains(body, `"pages":1`)
		})
		c, img := DoH("GET", fmt.Sprintf("%s/api/reader/image?chapterId=1&page=0&extractPdf=true&apiKey=%s", base, user.ApiKey), "", auth)
		if c != 200 || len(img) < 100 {
			t.Fatalf("render PDF page: %d, %d bytes %.200q\n%s", c, len(img), img, t.Logs(first))
		}
		t.Docker("rm", "-f", first)
		second := t.Name("2")
		start(second)
		c, body = Post(base+"/api/account/login", "application/json", `{"username":"quench","password":"Quench-Smoke-1"}`)
		if c != 200 || !strings.Contains(body, `"token"`) {
			t.Fatalf("admin login after restart: %d %.300s\n%s", c, body, t.Logs(second))
		}
		t.Logf("smoke test passed (kavita %s: read-only boot, config seeded, web UI, admin, PDF scanned and page rendered, version, admin kept across restart; user %s)", t.Want, u)
	})
}
