package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

var (
	pkiNow     = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	pkiNotBef  = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	pkiNotAft  = time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	expiredBef = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	expiredAft = time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	futureBef  = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	futureAft  = time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)
)

type keyCertPEM struct {
	certPEM []byte
	keyPEM  []byte
	certDER []byte
}

type testPKI struct {
	caCert     *x509.Certificate
	caKey      *ecdsa.PrivateKey
	caDER      []byte
	caPEM      []byte
	untrustCA  *x509.Certificate
	untrustKey *ecdsa.PrivateKey
	untrustDER []byte

	ed25519   keyCertPEM
	p256      keyCertPEM
	p384      keyCertPEM
	rsa2048   keyCertPEM
	expired   keyCertPEM
	wrongSAN  keyCertPEM
	caLeaf    keyCertPEM
	untrusted keyCertPEM
}

func encodeCertPEM(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func encodePKCS8KeyPEM(key any) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func makeCA(cn string, serial int64, maxPathLen int, maxPathLenZero bool) (*x509.Certificate, *ecdsa.PrivateKey, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"blood-interop"}},
		NotBefore:             pkiNotBef,
		NotAfter:              pkiNotAft,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            maxPathLen,
		MaxPathLenZero:        maxPathLenZero,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, nil, err
	}
	return cert, key, der, nil
}

func issueLeaf(
	issuer *x509.Certificate,
	issuerKey crypto.Signer,
	pub any,
	priv any,
	serial int64,
	cn string,
	dnsNames []string,
	ips []net.IP,
	notBef, notAft time.Time,
	isCA bool,
) (keyCertPEM, error) {
	ku := x509.KeyUsageDigitalSignature
	if isCA {
		ku |= x509.KeyUsageCertSign
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             notBef,
		NotAfter:              notAft,
		KeyUsage:              ku,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  isCA,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, issuer, pub, issuerKey)
	if err != nil {
		return keyCertPEM{}, err
	}
	keyPEM, err := encodePKCS8KeyPEM(priv)
	if err != nil {
		return keyCertPEM{}, err
	}
	return keyCertPEM{
		certPEM: encodeCertPEM(der),
		keyPEM:  keyPEM,
		certDER: der,
	}, nil
}

func generatePKI() (*testPKI, error) {
	caCert, caKey, caDER, err := makeCA("blood-interop-root", 1, -1, false)
	if err != nil {
		return nil, err
	}
	uCert, uKey, uDER, err := makeCA("blood-interop-untrusted", 2, -1, false)
	if err != nil {
		return nil, err
	}
	loopIPs := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}

	edPub, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	edKC, err := issueLeaf(caCert, caKey, edPub, edPriv, 10, "ed25519.test",
		[]string{"example.test", "ed25519.test"}, loopIPs, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	p256Key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	p256KC, err := issueLeaf(caCert, caKey, &p256Key.PublicKey, p256Key, 11, "example.test",
		[]string{"example.test", "p256.test", "*.wild.test"}, loopIPs, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	p384Key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, err
	}
	p384KC, err := issueLeaf(caCert, caKey, &p384Key.PublicKey, p384Key, 12, "p384.test",
		[]string{"p384.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	rsaKC, err := issueLeaf(caCert, caKey, &rsaKey.PublicKey, rsaKey, 13, "rsa.test",
		[]string{"rsa.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	expKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	expKC, err := issueLeaf(caCert, caKey, &expKey.PublicKey, expKey, 20, "expired.test",
		[]string{"expired.test"}, nil, expiredBef, expiredAft, false)
	if err != nil {
		return nil, err
	}

	wsKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	wsKC, err := issueLeaf(caCert, caKey, &wsKey.PublicKey, wsKey, 21, "other.test",
		[]string{"other.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	caLeafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	caLeafKC, err := issueLeaf(caCert, caKey, &caLeafKey.PublicKey, caLeafKey, 22, "caleaf.test",
		[]string{"caleaf.test"}, nil, pkiNotBef, pkiNotAft, true)
	if err != nil {
		return nil, err
	}

	utKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	utKC, err := issueLeaf(uCert, uKey, &utKey.PublicKey, utKey, 23, "untrusted.test",
		[]string{"untrusted.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	return &testPKI{
		caCert:     caCert,
		caKey:      caKey,
		caDER:      caDER,
		caPEM:      encodeCertPEM(caDER),
		untrustCA:  uCert,
		untrustKey: uKey,
		untrustDER: uDER,
		ed25519:    edKC,
		p256:       p256KC,
		p384:       p384KC,
		rsa2048:    rsaKC,
		expired:    expKC,
		wrongSAN:   wsKC,
		caLeaf:     caLeafKC,
		untrusted:  utKC,
	}, nil
}

func writePKIFixtures(dir string, pki *testPKI) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := map[string][]byte{
		"ca.pem":             pki.caPEM,
		"ed25519-cert.pem":   pki.ed25519.certPEM,
		"ed25519-key.pem":    pki.ed25519.keyPEM,
		"p256-cert.pem":      pki.p256.certPEM,
		"p256-key.pem":       pki.p256.keyPEM,
		"p384-cert.pem":      pki.p384.certPEM,
		"p384-key.pem":       pki.p384.keyPEM,
		"rsa-cert.pem":       pki.rsa2048.certPEM,
		"rsa-key.pem":        pki.rsa2048.keyPEM,
		"expired-cert.pem":   pki.expired.certPEM,
		"expired-key.pem":    pki.expired.keyPEM,
		"wrongsan-cert.pem":  pki.wrongSAN.certPEM,
		"wrongsan-key.pem":   pki.wrongSAN.keyPEM,
		"caleaf-cert.pem":    pki.caLeaf.certPEM,
		"caleaf-key.pem":     pki.caLeaf.keyPEM,
		"untrusted-cert.pem": pki.untrusted.certPEM,
		"untrusted-key.pem":  pki.untrusted.keyPEM,
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
	}
	return nil
}

type x509Case struct {
	id         string
	rootDER    []byte
	chainDER   [][]byte
	serverName string
	isIP       bool
	wantAccept bool
	note       string
}

func makeIntermediate(
	parent *x509.Certificate,
	parentKey crypto.Signer,
	cn string,
	serial int64,
	isCA bool,
	permittedDNS []string,
	excludedDNS []string,
	permittedIP []*net.IPNet,
) (*x509.Certificate, *ecdsa.PrivateKey, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, err
	}
	ku := x509.KeyUsageDigitalSignature
	if isCA {
		ku |= x509.KeyUsageCertSign
	}
	tmpl := &x509.Certificate{
		SerialNumber:                big.NewInt(serial),
		Subject:                     pkix.Name{CommonName: cn},
		NotBefore:                   pkiNotBef,
		NotAfter:                    pkiNotAft,
		KeyUsage:                    ku,
		BasicConstraintsValid:       true,
		IsCA:                        isCA,
		PermittedDNSDomainsCritical: len(permittedDNS) > 0 || len(excludedDNS) > 0 || len(permittedIP) > 0,
		PermittedDNSDomains:         permittedDNS,
		ExcludedDNSDomains:          excludedDNS,
		PermittedIPRanges:           permittedIP,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		return nil, nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, nil, err
	}
	return cert, key, der, nil
}

func buildX509Cases(pki *testPKI) ([]x509Case, error) {
	intermCert, intermKey, intermDER, err := makeIntermediate(pki.caCert, pki.caKey, "interm-ok", 100, true, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	intermLeafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	intermLeaf, err := issueLeaf(intermCert, intermKey, &intermLeafKey.PublicKey, intermLeafKey, 101, "chain.test",
		[]string{"chain.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	futKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	futLeaf, err := issueLeaf(pki.caCert, pki.caKey, &futKey.PublicKey, futKey, 102, "future.test",
		[]string{"future.test"}, nil, futureBef, futureAft, false)
	if err != nil {
		return nil, err
	}

	cnOnlyKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	cnOnlyLeaf, err := issueLeaf(pki.caCert, pki.caKey, &cnOnlyKey.PublicKey, cnOnlyKey, 103, "cnonly.test",
		nil, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	nonCAInterm, nonCAKey, nonCADER, err := makeIntermediate(pki.caCert, pki.caKey, "interm-nonca", 104, false, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	nonCALeafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	nonCALeaf, err := issueLeaf(nonCAInterm, nonCAKey, &nonCALeafKey.PublicKey, nonCALeafKey, 105, "nonca.test",
		[]string{"nonca.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	plRoot, plRootKey, plRootDER, err := makeCA("pathlen0-root", 106, 0, true)
	if err != nil {
		return nil, err
	}
	plInterm, plIntermKey, plIntermDER, err := makeIntermediate(plRoot, plRootKey, "pl-interm", 107, true, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	plLeafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	plLeaf, err := issueLeaf(plInterm, plIntermKey, &plLeafKey.PublicKey, plLeafKey, 108, "pl.test",
		[]string{"pl.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	ncPermInterm, ncPermKey, ncPermDER, err := makeIntermediate(pki.caCert, pki.caKey, "nc-perm", 109, true, []string{"good.test"}, nil, nil)
	if err != nil {
		return nil, err
	}
	ncGoodKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	ncGoodLeaf, err := issueLeaf(ncPermInterm, ncPermKey, &ncGoodKey.PublicKey, ncGoodKey, 110, "api.good.test",
		[]string{"api.good.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}
	ncBadKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	ncBadLeaf, err := issueLeaf(ncPermInterm, ncPermKey, &ncBadKey.PublicKey, ncBadKey, 111, "api.evil.test",
		[]string{"api.evil.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	ncExclInterm, ncExclKey, ncExclDER, err := makeIntermediate(pki.caCert, pki.caKey, "nc-excl", 112, true, nil, []string{"bad.test"}, nil)
	if err != nil {
		return nil, err
	}
	ncExclLeafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	ncExclLeaf, err := issueLeaf(ncExclInterm, ncExclKey, &ncExclLeafKey.PublicKey, ncExclLeafKey, 113, "sub.bad.test",
		[]string{"sub.bad.test"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	// GHSA-xgp8-3hg3-c2mh vector: permitted subtree accept.example.com vs leaf SAN *.example.com
	ghsaInterm, ghsaKey, ghsaDER, err := makeIntermediate(pki.caCert, pki.caKey, "nc-ghsa", 114, true, []string{"accept.example.com"}, nil, nil)
	if err != nil {
		return nil, err
	}
	ghsaLeafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	ghsaLeaf, err := issueLeaf(ghsaInterm, ghsaKey, &ghsaLeafKey.PublicKey, ghsaLeafKey, 115, "*.example.com",
		[]string{"*.example.com"}, nil, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	_, ipCIDR, _ := net.ParseCIDR("10.0.0.0/8")
	ncIPInterm, ncIPKey, ncIPDER, err := makeIntermediate(pki.caCert, pki.caKey, "nc-ip", 116, true, nil, nil, []*net.IPNet{ipCIDR})
	if err != nil {
		return nil, err
	}
	ncIPPassKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	ncIPPassLeaf, err := issueLeaf(ncIPInterm, ncIPKey, &ncIPPassKey.PublicKey, ncIPPassKey, 117, "10.1.2.3",
		nil, []net.IP{net.ParseIP("10.1.2.3")}, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}
	ncIPFailKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	ncIPFailLeaf, err := issueLeaf(ncIPInterm, ncIPKey, &ncIPFailKey.PublicKey, ncIPFailKey, 118, "192.168.1.1",
		nil, []net.IP{net.ParseIP("192.168.1.1")}, pkiNotBef, pkiNotAft, false)
	if err != nil {
		return nil, err
	}

	ekuClientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	ekuClientTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(119),
		Subject:               pkix.Name{CommonName: "clientonly.test"},
		NotBefore:             pkiNotBef,
		NotAfter:              pkiNotAft,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		DNSNames:              []string{"clientonly.test"},
	}
	ekuClientDER, err := x509.CreateCertificate(rand.Reader, ekuClientTmpl, pki.caCert, &ekuClientKey.PublicKey, pki.caKey)
	if err != nil {
		return nil, err
	}

	return []x509Case{
		{id: "valid-dns-exact", rootDER: pki.caDER, chainDER: [][]byte{pki.p256.certDER}, serverName: "example.test", wantAccept: true, note: "exact DNS SAN"},
		{id: "valid-dns-wildcard", rootDER: pki.caDER, chainDER: [][]byte{pki.p256.certDER}, serverName: "a.wild.test", wantAccept: true, note: "single-label wildcard DNS SAN"},
		{id: "valid-ipv4-san", rootDER: pki.caDER, chainDER: [][]byte{pki.p256.certDER}, serverName: "127.0.0.1", isIP: true, wantAccept: true, note: "IPv4 SAN"},
		{id: "valid-ipv6-san", rootDER: pki.caDER, chainDER: [][]byte{pki.p256.certDER}, serverName: "::1", isIP: true, wantAccept: true, note: "IPv6 SAN"},
		{id: "valid-intermediate-chain", rootDER: pki.caDER, chainDER: [][]byte{intermLeaf.certDER, intermDER}, serverName: "chain.test", wantAccept: true, note: "3-cert chain"},
		{id: "reject-expired", rootDER: pki.caDER, chainDER: [][]byte{pki.expired.certDER}, serverName: "expired.test", wantAccept: false, note: "NotAfter expired"},
		{id: "reject-not-yet-valid", rootDER: pki.caDER, chainDER: [][]byte{futLeaf.certDER}, serverName: "future.test", wantAccept: false, note: "NotBefore in future"},
		{id: "reject-wrong-san", rootDER: pki.caDER, chainDER: [][]byte{pki.wrongSAN.certDER}, serverName: "wrongsan.test", wantAccept: false, note: "SAN mismatch"},
		{id: "reject-cn-only-no-san", rootDER: pki.caDER, chainDER: [][]byte{cnOnlyLeaf.certDER}, serverName: "cnonly.test", wantAccept: false, note: "CN-only without SAN"},
		{id: "reject-non-ca-intermediate", rootDER: pki.caDER, chainDER: [][]byte{nonCALeaf.certDER, nonCADER}, serverName: "nonca.test", wantAccept: false, note: "intermediate IsCA=false"},
		{id: "reject-pathlen-exceeded", rootDER: plRootDER, chainDER: [][]byte{plLeaf.certDER, plIntermDER}, serverName: "pl.test", wantAccept: false, note: "pathLenConstraint=0"},
		{id: "nc-permitted-dns-pass", rootDER: pki.caDER, chainDER: [][]byte{ncGoodLeaf.certDER, ncPermDER}, serverName: "api.good.test", wantAccept: true, note: "NameConstraints permitted DNS"},
		{id: "nc-permitted-dns-fail", rootDER: pki.caDER, chainDER: [][]byte{ncBadLeaf.certDER, ncPermDER}, serverName: "api.evil.test", wantAccept: false, note: "NameConstraints outside permitted DNS"},
		{id: "nc-excluded-dns-fail", rootDER: pki.caDER, chainDER: [][]byte{ncExclLeaf.certDER, ncExclDER}, serverName: "sub.bad.test", wantAccept: false, note: "NameConstraints excluded DNS"},
		{id: "nc-ghsa-wildcard-permitted-subtree", rootDER: pki.caDER, chainDER: [][]byte{ghsaLeaf.certDER, ghsaDER}, serverName: "accept.example.com", wantAccept: false, note: "GHSA-xgp8-3hg3-c2mh wildcard SAN outside permitted subtree"},
		{id: "nc-permitted-ip-pass", rootDER: pki.caDER, chainDER: [][]byte{ncIPPassLeaf.certDER, ncIPDER}, serverName: "10.1.2.3", isIP: true, wantAccept: true, note: "NameConstraints permitted IP CIDR"},
		{id: "nc-permitted-ip-fail", rootDER: pki.caDER, chainDER: [][]byte{ncIPFailLeaf.certDER, ncIPDER}, serverName: "192.168.1.1", isIP: true, wantAccept: false, note: "NameConstraints outside permitted IP CIDR"},
		{id: "neg-eku-client-only", rootDER: pki.caDER, chainDER: [][]byte{ekuClientDER}, serverName: "clientonly.test", wantAccept: false, note: "ExtKeyUsage ClientAuth only"},
	}, nil
}
