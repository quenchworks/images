package smoke

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ML Metadata: a type written over gRPC is still there after a restart, on SQLite, MySQL (caching_sha2_password) and
// PostgreSQL. filter_query is gone upstream; the test pins that it is refused, not ignored.
func init() {
	register("ml-metadata", func(t *T) {
		const (
			pw    = "smoke-pw-1"
			mysql = "ghcr.io/quenchworks/images/mysql@sha256:40b6296bb2cea66b225f8d26bbecd4a11859dce69e48a7267fcfd38e58ac052e"
			pgsql = "ghcr.io/quenchworks/images/postgresql@sha256:f2aadd3d9651056f67735ec100ce255fabc86121bfa45f20fa2a06df82886d46"
		)
		u := t.User("1001")
		net_, my, pg := t.Name("net"), t.Name("mysql"), t.Name("pg")
		t.Docker("network", "create", net_)
		t.Cleanup(func() { docker("rm", "-f", my, pg); docker("network", "rm", net_) })
		t.Docker("run", "-d", "--name", my, "--network", net_, "--network-alias", "mysql", "-e", "MYSQL_ROOT_PASSWORD="+pw, "-e", "MYSQL_DATABASE=mlmd", mysql)
		t.Docker("run", "-d", "--name", pg, "--network", net_, "--network-alias", "postgres", "-e", "POSTGRES_PASSWORD="+pw, "-e", "POSTGRES_DB=mlmd", pgsql)

		h2 := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Protocols: new(http.Protocols)}}
		h2.Transport.(*http.Transport).Protocols.SetUnencryptedHTTP2(true)
		// one unary call with a hand-written protobuf body; returns the grpc-status and the reply
		call := func(port, method, msg string) (string, string) {
			b := binary.BigEndian.AppendUint32([]byte{0}, uint32(len(msg)))
			req, _ := http.NewRequest("POST", "http://127.0.0.1:"+port+"/ml_metadata.MetadataStoreService/"+method, bytes.NewReader(append(b, msg...)))
			req.Header.Set("Content-Type", "application/grpc")
			req.Header.Set("TE", "trailers")
			r, err := h2.Do(req)
			if err != nil {
				return err.Error(), ""
			}
			defer r.Body.Close()
			body, _ := io.ReadAll(r.Body)
			if s := r.Trailer.Get("Grpc-Status"); s != "" {
				return s, string(body)
			}
			return r.Header.Get("Grpc-Status"), string(body)
		}
		put := "\x0a\x0e\x12\x05smoke\x1a\x05\x0a\x01k\x10\x01" // context_type {name: "smoke", properties {"k": INT}}

		dir := t.TempDir()
		os.Chmod(dir, 0o777)
		os.WriteFile(filepath.Join(dir, "c.pb"), []byte(`connection_config { sqlite { filename_uri: "/d/m.db" connection_mode: READWRITE_OPENCREATE } }`), 0o644)
		for _, s := range []struct {
			name, port string
			args       []string
		}{
			{"sqlite", "18221", []string{"--metadata_store_server_config_file=/d/c.pb"}},
			{"mysql", "18222", []string{"--mysql_config_host=mysql", "--mysql_config_port=3306", "--mysql_config_database=mlmd", "--mysql_config_user=root", "--mysql_config_password=" + pw}},
			{"postgresql", "18223", []string{"--postgres_config_host=postgres", "--postgres_config_port=5432", "--postgres_config_dbname=mlmd", "--postgres_config_user=postgres", "--postgres_config_password=" + pw, "--metadata_source_config_type=postgresql"}},
		} {
			for run, name := range []string{t.Name(s.name + "1"), t.Name(s.name + "2")} {
				t.Cleanup(func() { docker("rm", "-f", name) })
				// the server gives up after a few tries while its database starts: restart it, as Kubernetes would
				t.Docker(append([]string{"run", "-d", "--name", name, "--restart", "on-failure:20", "--network", net_, "--read-only", "--tmpfs", "/tmp", "-v", dir + ":/d",
					"-p", "127.0.0.1:" + s.port + ":" + s.port, t.Image, "--grpc_port=" + s.port}, s.args...)...)
				t.waitFor(120, time.Second, name, s.name+": no answer", func() bool { c, _ := call(s.port, "GetContextTypes", ""); return c == "0" })
				if run == 0 {
					if c, _ := call(s.port, "PutContextType", put); c != "0" {
						t.Fatalf("%s: writing a type: grpc status %s\n%s", s.name, c, t.Logs(name))
					}
				}
				if c, r := call(s.port, "GetContextTypes", ""); c != "0" || !strings.Contains(r, "smoke") {
					t.Fatalf("%s: run %d: the type is not there: %s %q\n%s", s.name, run+1, c, r, t.Logs(name))
				}
				if c, _ := call(s.port, "GetContexts", "\x0a\x08\x22\x06id = 1"); c != "12" {
					t.Fatalf("%s: filter_query returned grpc status %s, expected 12 (unimplemented)", s.name, c)
				}
				t.Docker("rm", "-f", name)
			}
		}
		t.Logf("smoke test passed (a type kept across a restart on SQLite, MySQL and PostgreSQL, filter_query refused, read-only root; uid %s)", u)
	})
}
