package tlsutil

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
)

func TestInitKeepsCA(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, []string{"agentserver.netbird.cloud", "100.102.37.152"}); err != nil {
		t.Fatal(err)
	}
	fp1, _ := Fingerprint(filepath.Join(dir, CACert))
	verify := func(name string) error {
		ca, _ := readPEM(filepath.Join(dir, CACert))
		srv, _ := readPEM(filepath.Join(dir, ServerCert))
		caCert, _ := x509.ParseCertificate(ca)
		cert, _ := x509.ParseCertificate(srv)
		pool := x509.NewCertPool()
		pool.AddCert(caCert)
		_, err := cert.Verify(x509.VerifyOptions{DNSName: name, Roots: pool})
		return err
	}
	for _, n := range []string{"agentserver.netbird.cloud", "100.102.37.152"} {
		if err := verify(n); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
	}
	if verify("evil.example.com") == nil {
		t.Fatal("certificate must not be valid for other names")
	}
	// New names, same CA: devices don't need to trust a new one.
	if err := Init(dir, []string{"brain.lan"}); err != nil {
		t.Fatal(err)
	}
	if fp2, _ := Fingerprint(filepath.Join(dir, CACert)); fp2 != fp1 {
		t.Fatal("CA changed on renewal")
	}
	if err := verify("brain.lan"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(filepath.Join(dir, CAKey)); st.Mode().Perm() != 0o600 {
		t.Fatalf("ca.key mode %v", st.Mode())
	}
}
