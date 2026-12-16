package smoke

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// wazuhPKI writes a CA, a node certificate (CN=indexer) and an admin client certificate (CN=admin) in the file
// names the indexer's opensearch.yml expects, keys in PKCS#8 as the security plugin requires.
func wazuhPKI(t *T, dir string) tls.Certificate {
	now := time.Now()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "smoke-ca"}, IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour)}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("ca: %v", err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	write := func(name string, typ string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: b}), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("root-ca.pem", "CERTIFICATE", caDER)
	leaf := func(base, cn string, serial int64, server bool) tls.Certificate {
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		tpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: cn},
			NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
		if server {
			tpl.ExtKeyUsage = append(tpl.ExtKeyUsage, x509.ExtKeyUsageServerAuth)
			tpl.DNSNames = []string{"indexer", "localhost"}
			tpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
		}
		der, err := x509.CreateCertificate(rand.Reader, tpl, ca, &k.PublicKey, caKey)
		if err != nil {
			t.Fatalf("%s: %v", cn, err)
		}
		kb, _ := x509.MarshalPKCS8PrivateKey(k)
		write(base+".pem", "CERTIFICATE", der)
		write(base+"-key.pem", "PRIVATE KEY", kb)
		return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
	}
	leaf("indexer", "indexer", 2, true)
	return leaf("admin", "admin", 3, false)
}

func init() {
	// The Wazuh indexer with the security plugin on, its TLS material mounted, on a read-only root: the security
	// index initializes from the shipped YAML, the cluster answers over HTTPS to the admin certificate, every Wazuh
	// plugin loads (the swapped security-analytics and notifications jars among them), an index takes a document
	// and finds it, and the engine is up beside OpenSearch.
	register("wazuh-indexer", func(t *T) {
		dir := t.TempDir()
		admin := wazuhPKI(t, dir)
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp:exec,uid=1001",
			"--tmpfs", "/conf:uid=1001", "--tmpfs", "/var/lib/wazuh-indexer:uid=1001", "--tmpfs", "/var/log/wazuh-indexer:uid=1001",
			"-v", dir + ":/etc/wazuh-indexer/certs:ro", "-e", "OPENSEARCH_JAVA_OPTS=-Xms768m -Xmx768m",
			"-p", "127.0.0.1:19200:9200"},
			"-Ebootstrap.memory_lock=false",
			"-Eplugins.security.allow_default_init_securityindex=true")
		c := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, Certificates: []tls.Certificate{admin}}}}
		do := func(method, path, body string) (int, string) {
			req, _ := http.NewRequest(method, "https://127.0.0.1:19200"+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			r, err := c.Do(req)
			if err != nil {
				return 0, err.Error()
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, string(b)
		}
		t.waitFor(240, time.Second, name, "the cluster never reported green or yellow", func() bool {
			code, b := do("GET", "/_cluster/health", "")
			return code == 200 && (strings.Contains(b, `"green"`) || strings.Contains(b, `"yellow"`))
		})
		code, plugins := do("GET", "/_cat/plugins?h=component,version", "")
		for _, p := range []string{"wazuh-indexer-security", "wazuh-indexer-security-analytics", "wazuh-indexer-content-manager",
			"wazuh-indexer-notifications-core", "wazuh-indexer-alerting", "wazuh-indexer-setup"} {
			if code != 200 || !strings.Contains(plugins, p) {
				t.Fatalf("plugin %s not loaded: %d %s", p, code, plugins)
			}
		}
		if t.Want != "" && !strings.Contains(plugins, t.Want) {
			t.Fatalf("no plugin at version %s: %s", t.Want, plugins)
		}
		if code, b := do("PUT", "/smoke/_doc/1?refresh=true", `{"msg":"quench wazuh smoke"}`); code != 201 {
			t.Fatalf("index a document: %d %s", code, b)
		}
		if code, b := do("GET", "/smoke/_search?q=msg:wazuh", ""); code != 200 || !strings.Contains(b, "quench wazuh smoke") {
			t.Fatalf("search: %d %s", code, b)
		}
		t.waitFor(60, time.Second, name, "the engine never opened its API socket", func() bool {
			_, err := docker("exec", name, "test", "-S", "/var/lib/wazuh-indexer/engine/sockets/engine-api-http.sock")
			return err == nil
		})
	})
}
