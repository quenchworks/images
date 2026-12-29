package smoke

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs with the data on a volume: no start without an admin or with the key upstream printed; then the
	// setup pages are closed, the seeder's public password is refused, and the admin bills a customer. Checked: the total, the
	// PDF with and without a logo, an invoice that the scheduler makes, a backup with uploads and database, all of it after a
	// restart. The same on PostgreSQL and MariaDB, where the setup pages stay closed while the database is away.
	register("invoiceshelf", func(t *T) {
		const base = "http://127.0.0.1:18089"
		const email, pw = "smoke@quench-works.com", "Smoke-Invoice-2026"
		const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
		u := t.User("1001")
		net := t.Name("net")
		t.Docker("network", "create", net)
		t.Cleanup(func() { docker("network", "rm", net) })
		flagsFor := func(kind string, env ...string) []string {
			vol := t.Name("data-" + kind)
			t.Docker("volume", "create", vol)
			t.Cleanup(func() { docker("volume", "rm", vol) })
			f := []string{"--read-only", "--tmpfs", "/tmp:rw,mode=1777", "--network", net, "-v", vol + ":/var/lib/invoiceshelf", "-p", "127.0.0.1:18089:8080", "-e", "APP_URL=" + base}
			for _, e := range env {
				f = append(f, "-e", e)
			}
			return f
		}
		key := "APP_KEY=base64:UXVlbmNoS29lbFNtb2tlS2V5MDEyMzQ1Njc4OWFiYzA="
		admin := []string{key, "ADMIN_EMAIL=" + email, "ADMIN_PASSWORD=" + pw, "COMPANY_NAME=Smoke & Söhne", "COMPANY_COUNTRY=DE", "COMPANY_CURRENCY=EUR", "COMPANY_TIMEZONE=Europe/Berlin"}
		for want, env := range map[string][]string{
			"set ADMIN_EMAIL and ADMIN_PASSWORD": {key},
			"APP_KEY is not set":                 append([]string{"APP_KEY=base64:kgk/4DW1vEVy7aEvet5FPp5un6PIGe/so8H0mvoUtW0="}, admin[1:]...),
			"COMPANY_CURRENCY is not known":      append(append([]string{}, admin...), "COMPANY_CURRENCY=XXX"),
		} {
			if out, code := t.RunCode(flagsFor("no"+fmt.Sprint(len(want)), env...)); code == 0 || !strings.Contains(out, want) {
				t.Fatalf("a start that must fail with %q: exit %d\n%s", want, code, out)
			}
		}

		noFollow := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		token := ""
		// call returns the status, the redirect target and the body
		call := func(method, path string, body any) (int, string, []byte) {
			var rd io.Reader
			if body != nil {
				b, _ := json.Marshal(body)
				rd = bytes.NewReader(b)
			}
			req, _ := http.NewRequest(method, base+path, rd)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json")
			req.Header.Set("company", "1")
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			r, err := noFollow.Do(req)
			if err != nil {
				return 0, "", []byte(err.Error())
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, r.Header.Get("Location"), b
		}
		type M = map[string]any
		must := func(name, method, path string, body any, into any) []byte {
			c, _, b := call(method, path, body)
			if c < 200 || c > 299 {
				t.Fatalf("%s %s: %d\n%.1500s\n%s", method, path, c, b, t.Logs(name))
			}
			if into != nil {
				if err := json.Unmarshal(b, into); err != nil {
					t.Fatalf("%s %s: %v\n%.500s", method, path, err, b)
				}
			}
			return b
		}
		closed := func(when string) {
			for _, r := range [][2]string{{"GET", "/installation"}, {"GET", "/index.php/installation"}, {"GET", "/api/v1/installation/wizard-step"}, {"POST", "/api/v1/installation/wizard-step"},
				{"POST", "/api/v1/installation/login"}, {"POST", "/api/v1/installation/database/config"}, {"PUT", "/api/v1/installation/set-domain"}, {"POST", "/index.php/api/v1/installation/database/config"}} {
				c, at, b := call(r[0], r[1], M{"profile_complete": 0, "app_url": base, "database_connection": "sqlite", "database_name": "/tmp/taken.sqlite"})
				if !(c == 302 && strings.HasSuffix(at, "/login")) && c < 500 && c != 404 {
					t.Fatalf("%s: %s %s is open: %d %s\n%.300s", when, r[0], r[1], c, at, b)
				}
			}
		}
		login := func(user, pass string) int {
			token = ""
			c, _, b := call("POST", "/api/v1/auth/login", M{"username": user, "password": pass, "device_name": "smoke"})
			var o struct{ Token string }
			_ = json.Unmarshal(b, &o)
			token = o.Token
			return c
		}
		start := func(name string, flags []string) {
			t.Start(name, flags)
			t.WaitHTTP(base+"/login", 180, name)
			closed("after the start")
			if c := login("admin@invoiceshelf.com", "invoiceshelf@123"); c != 422 {
				t.Fatalf("the seeder's account: %d", c)
			}
			if c := login(email, "wrong-password"); c != 422 {
				t.Fatalf("a wrong password: %d", c)
			}
			if c := login(email, pw); c != 200 || token == "" {
				t.Fatalf("sign-in: %d\n%s", c, t.Logs(name))
			}
		}
		type invoice struct {
			ID     int    `json:"id"`
			Total  int    `json:"total"`
			Hash   string `json:"unique_hash"`
			Number string `json:"invoice_number"`
		}
		invoices := func(name string) (l []invoice) {
			var o struct{ Data []invoice }
			must(name, "GET", "/api/v1/invoices?limit=50", nil, &o)
			return o.Data
		}
		pdf := func(name string, i invoice) []byte {
			b := must(name, "GET", "/invoices/pdf/"+i.Hash, nil, nil)
			if !bytes.HasPrefix(b, []byte("%PDF-")) || len(b) < 5000 {
				t.Fatalf("no PDF for %s: %d bytes\n%.300s", i.Number, len(b), b)
			}
			return b
		}
		bill := func(name string) invoice {
			var cur struct {
				Data []struct {
					ID   int
					Code string
				}
			}
			must(name, "GET", "/api/v1/currencies", nil, &cur)
			eur := 0
			for _, c := range cur.Data {
				if c.Code == "EUR" {
					eur = c.ID
				}
			}
			var set M
			must(name, "GET", "/api/v1/company/settings?settings[]=currency&settings[]=time_zone", nil, &set)
			if fmt.Sprint(set["currency"]) != fmt.Sprint(eur) || set["time_zone"] != "Europe/Berlin" {
				t.Fatalf("the company's settings: %v, EUR is %d", set, eur)
			}
			var cust struct{ Data struct{ ID int } }
			must(name, "POST", "/api/v1/customers", M{"name": "Käufer & Co", "email": "buyer@quench-works.com", "currency_id": eur, "enable_portal": false,
				"billing": M{"name": "Käufer & Co", "city": "Köln"}, "shipping": M{}}, &cust)
			var next struct {
				Next string `json:"nextNumber"`
			}
			must(name, "GET", fmt.Sprintf("/api/v1/next-number?key=invoice&userId=%d", cust.Data.ID), nil, &next)
			items := []M{{"name": "Consulting", "description": "two days", "quantity": 2, "price": 45050, "discount_type": "fixed", "discount": 0, "discount_val": 0, "tax": 0, "total": 90100, "taxes": []M{}}}
			doc := M{"invoice_date": time.Now().UTC().Format("2006-01-02"), "due_date": time.Now().UTC().AddDate(0, 0, 7).Format("2006-01-02"), "customer_id": cust.Data.ID, "currency_id": eur, "invoice_number": next.Next, "exchange_rate": 1, "discount": 0, "discount_type": "fixed", "discount_val": 0,
				"sub_total": 1, "total": 1, "tax": 0, "template_name": "invoice1", "items": items, "taxes": []M{}}
			var inv struct{ Data invoice }
			must(name, "POST", "/api/v1/invoices", doc, &inv)
			if inv.Data.Total != 90100 || inv.Data.Number != "INV-000001" {
				t.Fatalf("the invoice: %+v", inv.Data)
			}
			pdf(name, inv.Data)
			// the scheduler bills this one within two minutes
			for k, v := range (M{"starts_at": time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02"), "send_automatically": false, "status": "ACTIVE", "frequency": "* * * * *", "limit_by": "COUNT", "limit_count": 1, "sub_total": 90100, "total": 90100}) {
				doc[k] = v
			}
			must(name, "POST", "/api/v1/recurring-invoices", doc, nil)
			return inv.Data
		}
		// backup asks for one on InvoiceShelf's private disk and returns a shell command's output that sees it as $z
		backup := func(name, option, cmd string) string {
			var disks struct {
				Data []struct {
					ID     int
					Name   string
					Driver string
				}
			}
			must(name, "GET", "/api/v1/disks", nil, &disks)
			id := 0
			for _, d := range disks.Data {
				if d.Name == "local_private" {
					id = d.ID
				}
			}
			must(name, "POST", "/api/v1/backups", M{"option": option, "file_disk_id": id}, nil)
			return t.Docker("exec", name, "sh", "-c", `z="$(find /var/lib/invoiceshelf/storage/app -name '`+option+`-*.zip' | tail -1)" && test -n "$z" && `+cmd)
		}
		recurring := func(name string) {
			t.waitFor(150, 3*time.Second, name, "the scheduler made no invoice", func() bool { return len(invoices(name)) == 2 })
		}

		flags := flagsFor("sqlite", admin...)
		name := t.Name("")
		start(name, flags)
		first := bill(name)
		plain := len(pdf(name, first))
		must(name, "POST", "/api/v1/company/upload-logo", M{"company_logo": `{"name":"logo.png","data":"data:image/png;base64,` + png + `"}`}, nil)
		if b := pdf(name, first); !bytes.Contains(b, []byte("/Subtype /Image")) {
			t.Fatalf("the logo is not in the PDF: %d bytes, %d without it", len(b), plain)
		}
		backup(name, "full", "true")
		zips := backup(name, "full", `unzip -l "$z"`)
		if !strings.Contains(zips, "logo.png") || !strings.Contains(zips, "db-dumps/") || strings.Count(zips, ".zip\n") > 1 {
			t.Fatalf("the backup has no logo, no database, or the last backup:\n%s", zips)
		}
		recurring(name)
		docker("rm", "-f", name)
		again := t.Name("again")
		start(again, flags)
		if l := invoices(again); len(l) != 2 {
			t.Fatalf("invoices after a restart: %+v", l)
		}
		pdf(again, first)
		docker("rm", "-f", again)

		for kind, d := range map[string][]string{
			"pgsql":   {leantimePostgres, "POSTGRES_PASSWORD=" + pw, "POSTGRES_USER=invoices", "POSTGRES_DB=shelf"},
			"mariadb": {snipeMariaDB, "MARIADB_ROOT_PASSWORD=" + pw, "MARIADB_PASSWORD=" + pw, "MARIADB_USER=invoices", "MARIADB_DATABASE=shelf"},
		} {
			db := t.Name("db-" + kind)
			args := []string{"run", "-d", "--name", db, "--network", net, "--network-alias", "db-" + kind}
			for _, e := range d[1:] {
				args = append(args, "-e", e)
			}
			t.Cleanup(func() { docker("rm", "-f", db) })
			t.Docker(append(args, d[0])...)
			name := t.Name(kind)
			start(name, flagsFor(kind, append(admin, "DB_CONNECTION="+kind, "DB_HOST=db-"+kind, "DB_DATABASE=shelf", "DB_USERNAME=invoices", "DB_PASSWORD="+pw)...))
			inv := bill(name)
			backup(name, "only-db", `unzip -p "$z" | grep -a -q INV-000001`)
			recurring(name)
			t.Docker("stop", "-t", "20", db)
			closed("without the database")
			t.Docker("start", db)
			t.waitFor(60, time.Second, name, "no answer after the database came back", func() bool { c, _, _ := call("GET", "/api/v1/invoices", nil); return c == 200 })
			closed("after the database came back")
			pdf(name, inv)
			docker("rm", "-f", name, db)
		}
		t.Logf("smoke test passed (invoiceshelf %s: read-only boot, set up before it listens, setup pages closed also without a database, invoice, PDF with logo, recurring invoice, backup, restart; SQLite, PostgreSQL and MariaDB; user %s)", t.Want, u)
	})
}
