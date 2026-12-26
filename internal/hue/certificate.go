package hue

import (
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
)

// rootsPEM holds the private authorities that sign Bridge certificates. See
// roots.md for their origin and how to generate the file:
//
//	root-bridge     SHA-256 f0bd8e6509e82f774d63bc009d5388c969fe3dcf7d6d541d6351b72b898d8acf
//	Hue Root CA 01  SHA-256 d8b89448b2af8e1676185ac07219ee9dcbc8f01c122a026a2a4b7b5cfe0328b8
//
//go:embed roots.pem
var rootsPEM []byte

var signifyRoots = sync.OnceValue(func() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(rootsPEM)
	return pool
})

func pinOf(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

// verifyIssuer checks that roots issued the first certificate to bridgeID. The
// name is in the common name, which x509 does not compare with host names.
func verifyIssuer(certs []*x509.Certificate, roots *x509.CertPool, bridgeID string) error {
	if len(certs) == 0 {
		return Errorf(KindCertificate, "no certificate")
	}
	intermediates := x509.NewCertPool()
	for _, cert := range certs[1:] {
		intermediates.AddCert(cert)
	}
	if _, err := certs[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates}); err != nil {
		return fmt.Errorf("verifying the bridge certificate: %w", err)
	}
	if name := certs[0].Subject.CommonName; !strings.EqualFold(name, bridgeID) {
		return Errorf(KindCertificate, "certificate belongs to bridge %q, not %q", name, bridgeID)
	}
	return nil
}
