package smoke

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	// The Wazuh manager on a read-only root, every tree it writes on tmpfs (seeded by the entrypoint), with a test
	// CA, the indexer's CA and a connector pair staged and the indexer password in the environment: the resolver
	// issues the listener and API pairs from the staged CA, all seven daemons run, the Server API serves the issued
	// certificate (verified against the test CA, its authority key id the CA's own) and logs in with the password it generated and reports its version, WAZUH_INDEXER_HOSTS replaces the indexer list, and the cluster key
	// is no longer the image's placeholder.
	register("wazuh-manager", func(t *T) {
		dir := t.TempDir()
		now := time.Now()
		caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		caTpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "smoke-ca"}, IsCA: true,
			BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
			NotBefore: now.Add(-time.Hour), NotAfter: now.Add(48 * time.Hour),
			// Not the SHA-1 of the key, as Go (and the resolver) would compute it: the issued pairs must carry
			// this id as their authority key id, or OpenSSL clients cannot find their issuer.
			SubjectKeyId: []byte("quench-smoke-ca-skid")}
		caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
		if err != nil {
			t.Fatalf("ca: %v", err)
		}
		ca, _ := x509.ParseCertificate(caDER)
		write := func(name, typ string, b []byte) {
			if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: b}), 0o644); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
		}
		caKeyDER, _ := x509.MarshalPKCS8PrivateKey(caKey)
		write("root-ca.pem", "CERTIFICATE", caDER)
		write("root-ca.key", "PRIVATE KEY", caKeyDER)
		write("indexer-ca.pem", "CERTIFICATE", caDER)
		connKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		connDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(2),
			Subject: pkix.Name{CommonName: "wazuh-manager"}, BasicConstraintsValid: true,
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
			NotBefore: now.Add(-time.Hour), NotAfter: now.Add(48 * time.Hour)}, ca, &connKey.PublicKey, caKey)
		if err != nil {
			t.Fatalf("connector pair: %v", err)
		}
		connKeyDER, _ := x509.MarshalPKCS8PrivateKey(connKey)
		write("indexer-connector.pem", "CERTIFICATE", connDER)
		write("indexer-connector-key.pem", "PRIVATE KEY", connKeyDER)

		name := t.Name("")
		flags := []string{"--read-only", "--tmpfs", "/tmp", "--tmpfs", "/run", "-v", dir + ":/stage:ro",
			"-e", "WAZUH_MANAGER_STAGE_DIR=/stage", "-e", "WAZUH_INDEXER_HOSTS=https://indexer-a:9200 https://indexer-b:9200", "-e", "WAZUH_INDEXER_MANAGER_PASSWORD=Smoke.Indexer_2026-pass",
			"-p", "127.0.0.1:15500:55000"}
		for _, d := range []string{"/etc/wazuh-manager", "/var/wazuh-manager/queue", "/var/wazuh-manager/logs",
			"/var/wazuh-manager/data", "/var/wazuh-manager/backup", "/var/wazuh-manager/var", "/var/wazuh-manager/tmp",
			"/var/wazuh-manager/api/configuration"} {
			flags = append(flags, "--tmpfs", d+":exec,size=256m")
		}
		t.Start(name, flags)
		status := ""
		t.waitFor(180, time.Second, name, "the manager's seven daemons never all ran", func() bool {
			status, _ = docker("exec", name, "/var/wazuh-manager/bin/wazuh-manager-control", "status")
			return strings.Count(status, " is running") == 7
		})
		env, _ := docker("exec", name, "cat", "/etc/wazuh-manager/export/credentials.env")
		pw := ""
		for _, l := range strings.Split(env, "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(l), "WAZUH_MANAGER_API_PASSWORD="); ok {
				pw = strings.Trim(v, `"'`)
			}
		}
		if pw == "" {
			t.Fatalf("no generated API password in export/credentials.env")
		}
		pool := x509.NewCertPool()
		pool.AddCert(ca)
		c := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
			TLSClientConfig: &tls.Config{RootCAs: pool}}}
		do := func(method, path, token string) (int, string) {
			req, _ := http.NewRequest(method, "https://127.0.0.1:15500"+path, nil)
			if token == "" {
				req.SetBasicAuth("wazuh", pw)
			} else {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			r, err := c.Do(req)
			if err != nil {
				return 0, err.Error()
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, string(b)
		}
		var code int
		var body string
		t.waitFor(60, 2*time.Second, name, "the Server API never accepted the generated password", func() bool {
			code, body = do("POST", "/security/user/authenticate", "")
			return code == 200
		})
		var auth struct {
			Data struct {
				Token string `json:"token"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &auth); err != nil || auth.Data.Token == "" {
			t.Fatalf("authenticate: %d %s", code, body)
		}
		code, info := do("GET", "/", auth.Data.Token)
		if code != 200 || (t.Want != "" && !strings.Contains(info, `"api_version": "`+t.Want+`"`)) {
			t.Fatalf("GET /: %d %s (want api_version %s)", code, info, t.Want)
		}
		apid, _ := docker("exec", name, "cat", "/etc/wazuh-manager/certs/apid.pem")
		blk, _ := pem.Decode([]byte(apid))
		if blk == nil {
			t.Fatalf("no certificate in /etc/wazuh-manager/certs/apid.pem")
		}
		leafCert, err := x509.ParseCertificate(blk.Bytes)
		if err != nil || string(leafCert.AuthorityKeyId) != "quench-smoke-ca-skid" {
			t.Fatalf("the API certificate's authority key id is %x, not the CA's subject key id (OpenSSL clients will reject it)", leafCert.AuthorityKeyId)
		}
		if conf, _ := docker("exec", name, "cat", "/etc/wazuh-manager/wazuh-manager.conf"); !strings.Contains(conf, "<host>https://indexer-a:9200</host>") ||
			!strings.Contains(conf, "<host>https://indexer-b:9200</host>") || strings.Contains(conf, "127.0.0.1:9200") {
			t.Fatalf("WAZUH_INDEXER_HOSTS did not replace the indexer list in wazuh-manager.conf")
		}
		if n, _ := docker("exec", name, "grep", "-c", "__QUENCH_CLUSTER_KEY__", "/etc/wazuh-manager/wazuh-manager.conf"); strings.TrimSpace(n) != "0" {
			t.Fatalf("the cluster key is still the image's placeholder")
		}
	})
}
