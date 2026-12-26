package hue

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// issue signs a certificate for name. A nil parent makes it a root.
func issue(t *testing.T, parent *authority, name string, isCA bool, notAfter time.Time) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-48 * time.Hour),
		NotAfter:              notAfter,
		IsCA:                  isCA,
		BasicConstraintsValid: true,
	}
	signer := &authority{cert: template, key: key}
	if parent != nil {
		signer = parent
	}
	der, err := x509.CreateCertificate(rand.Reader, template, signer.cert, &key.PublicKey, signer.key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("ParseCertificate: %v", err)
	}
	return &authority{cert: cert, key: key}
}

func TestVerifyIssuer(t *testing.T) {
	const id = "001788FFFE000000"
	later, past := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	root := issue(t, nil, "root-bridge", true, later)
	other := issue(t, nil, "root-bridge", true, later)
	middle := issue(t, root, "intermediate", true, later)
	roots := x509.NewCertPool()
	roots.AddCert(root.cert)

	chain := func(all ...*authority) []*x509.Certificate {
		certs := make([]*x509.Certificate, 0, len(all))
		for _, a := range all {
			certs = append(certs, a.cert)
		}
		return certs
	}
	for _, tt := range []struct {
		name  string
		certs []*x509.Certificate
		ok    bool
	}{
		{"signed", chain(issue(t, root, "001788fffe000000", false, later)), true},
		{"signed through an intermediate", chain(issue(t, middle, id, false, later), middle), true},
		{"missing intermediate", chain(issue(t, middle, id, false, later)), false},
		{"another bridge", chain(issue(t, root, "001788fffe000001", false, later)), false},
		{"another authority with the same name", chain(issue(t, other, id, false, later)), false},
		{"self-signed", chain(issue(t, nil, id, false, later)), false},
		{"expired", chain(issue(t, root, id, false, past)), false},
		{"no certificate", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := verifyIssuer(tt.certs, roots, id); (err == nil) != tt.ok {
				t.Errorf("verifyIssuer: got = %v, want ok = %t", err, tt.ok)
			}
		})
	}
}

func TestSignifyRoots(t *testing.T) {
	want := map[string]string{
		"root-bridge":    "f0bd8e6509e82f774d63bc009d5388c969fe3dcf7d6d541d6351b72b898d8acf",
		"Hue Root CA 01": "d8b89448b2af8e1676185ac07219ee9dcbc8f01c122a026a2a4b7b5cfe0328b8",
	}
	count := 0
	for rest := rootsPEM; ; count++ {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			break
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatalf("ParseCertificate: %v", err)
		}
		if got := pinOf(cert); got != want[cert.Subject.CommonName] {
			t.Errorf("%s: got = %s, want = %s", cert.Subject.CommonName, got, want[cert.Subject.CommonName])
		}
		if _, err := cert.Verify(x509.VerifyOptions{Roots: signifyRoots()}); err != nil {
			t.Errorf("%s is not usable as a root: %v", cert.Subject.CommonName, err)
		}
	}
	if count != len(want) {
		t.Errorf("roots: got = %d, want = %d", count, len(want))
	}
}
