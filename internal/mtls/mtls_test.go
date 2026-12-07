package mtls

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
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type pair struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// mint writes <name>.pem and <name>-key.pem into dir. With no parent it is a self-signed CA.
func mint(t *testing.T, dir, name string, parent *pair) *pair {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: parent == nil,
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	signer, signerKey := tmpl, key
	if parent != nil {
		signer, signerKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signer, &key.PublicKey, signerKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	os.WriteFile(filepath.Join(dir, name+".pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	os.WriteFile(filepath.Join(dir, name+"-key.pem"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600)
	cert, _ := x509.ParseCertificate(der)
	return &pair{cert, key}
}

func TestOnlyPeersWithACertFromOurCAGetThrough(t *testing.T) {
	dir := t.TempDir()
	ca := mint(t, dir, "ca", nil)
	mint(t, dir, "server", ca)
	mint(t, dir, "client", ca)
	mint(t, dir, "rogue", mint(t, dir, "rogue-ca", nil)) // a valid cert, from the wrong CA
	load := func(name string) *tls.Config {
		c, err := Config(filepath.Join(dir, name+".pem"), filepath.Join(dir, name+"-key.pem"), filepath.Join(dir, "ca.pem"))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "hi") }))
	srv.TLS = load("server")
	srv.StartTLS()
	defer srv.Close()

	noCert := load("client")
	noCert.Certificates = nil
	for _, tc := range []struct {
		name string
		cfg  *tls.Config
		ok   bool
	}{{"client", load("client"), true}, {"rogue", load("rogue"), false}, {"no certificate", noCert, false}} {
		resp, err := (&http.Client{Transport: &http.Transport{TLSClientConfig: tc.cfg}}).Get(srv.URL)
		if resp != nil {
			resp.Body.Close()
		}
		if (err == nil) != tc.ok {
			t.Errorf("%s: err=%v, want ok=%v", tc.name, err, tc.ok)
		}
	}
}
