package dbs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	path string // PEM file on disk
}

var serialCounter int64 = 1

func nextSerial() *big.Int {
	serialCounter++
	return big.NewInt(serialCounter)
}

func newTestCA(t *testing.T, dir, name string) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          nextSerial(),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	path := filepath.Join(dir, name+".pem")
	writePEM(t, path, "CERTIFICATE", der)
	return testCA{cert: cert, key: key, path: path}
}

// issue signs a leaf certificate and returns it plus the paths of its PEM cert and key files.
func (ca testCA) issue(t *testing.T, dir, name string, dnsNames []string, notAfter time.Time, client bool) (tls.Certificate, string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	usage := x509.ExtKeyUsageServerAuth
	if client {
		usage = x509.ExtKeyUsageClientAuth
	}
	tmpl := &x509.Certificate{
		SerialNumber: nextSerial(),
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     dnsNames,
		NotBefore:    time.Now().Add(-2 * time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(dir, name+".crt")
	keyPath := filepath.Join(dir, name+".key")
	writePEM(t, certPath, "CERTIFICATE", der)
	writePEM(t, keyPath, "EC PRIVATE KEY", keyDER)
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	return pair, certPath, keyPath
}

func writePEM(t *testing.T, path, typ string, der []byte) {
	t.Helper()
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
}

// handshake runs a TLS handshake between a server using serverCert and a client using clientCfg.
// When clientCAs is non-nil the server requires and verifies a client certificate.
func handshake(t *testing.T, serverCert tls.Certificate, clientCAs *x509.CertPool, clientCfg *tls.Config) error {
	t.Helper()
	// Real loopback TCP: kernel buffering avoids the deadlocks net.Pipe causes when one side
	// sends an alert while the other is still writing.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	srvCfg := &tls.Config{Certificates: []tls.Certificate{serverCert}}
	if clientCAs != nil {
		srvCfg.ClientAuth = tls.RequireAndVerifyClientCert
		srvCfg.ClientCAs = clientCAs
	}
	srvDone := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			srvDone <- err
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		srv := tls.Server(c, srvCfg)
		err = srv.Handshake()
		if err == nil {
			// TLS 1.3 verifies the client cert after the client's handshake returns; a read surfaces it.
			_, err = srv.Read(make([]byte, 1))
		}
		srvDone <- err
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	cli := tls.Client(conn, clientCfg)
	if err := cli.Handshake(); err != nil {
		return err
	}
	if _, err := cli.Write([]byte{0}); err != nil {
		return err
	}
	return <-srvDone
}

func TestParseTLSMode(t *testing.T) {
	cases := map[string]TLSMode{
		"":             TLSDisable,
		"bogus":        TLSDisable,
		"disable":      TLSDisable,
		"Require":      TLSRequire,
		"verify-ca":    TLSVerifyCA,
		"VERIFY_CA":    TLSVerifyCA,
		" Verify-Full": TLSVerifyFull,
	}
	for in, want := range cases {
		if got := ParseTLSMode(in); got != want {
			t.Errorf("ParseTLSMode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildTLSConfig_DisableReturnsNil(t *testing.T) {
	tc, err := BuildTLSConfig(TLSConfig{Mode: TLSDisable, CAPath: "/does/not/exist"}, "db.example")
	if tc != nil || err != nil {
		t.Fatalf("expected nil, nil for Disable; got %v, %v", tc, err)
	}
	var nilCfg *TLSConfig
	if nilCfg.Enabled() {
		t.Error("nil TLSConfig must not be enabled")
	}
}

func TestTLSModes_ServerVerification(t *testing.T) {
	dir := t.TempDir()
	ca := newTestCA(t, dir, "ca")
	otherCA := newTestCA(t, dir, "other-ca")
	goodCert, _, _ := ca.issue(t, dir, "server", []string{"db.example"}, time.Now().Add(time.Hour), false)
	expiredCert, _, _ := ca.issue(t, dir, "expired", []string{"db.example"}, time.Now().Add(-time.Hour), false)

	tests := []struct {
		name       string
		cfg        TLSConfig
		serverName string
		cert       tls.Certificate
		wantTitle  string // "" = handshake must succeed
	}{
		{"verify-full ok", TLSConfig{Mode: TLSVerifyFull, CAPath: ca.path}, "db.example", goodCert, ""},
		{"verify-full wrong name", TLSConfig{Mode: TLSVerifyFull, CAPath: ca.path}, "other.example", goodCert, "Certificate Hostname Mismatch"},
		{"verify-full unknown CA", TLSConfig{Mode: TLSVerifyFull, CAPath: otherCA.path}, "db.example", goodCert, "Untrusted Server Certificate"},
		{"verify-full expired", TLSConfig{Mode: TLSVerifyFull, CAPath: ca.path}, "db.example", expiredCert, "Server Certificate Expired"},
		{"verify-ca ignores name", TLSConfig{Mode: TLSVerifyCA, CAPath: ca.path}, "other.example", goodCert, ""},
		{"verify-ca unknown CA", TLSConfig{Mode: TLSVerifyCA, CAPath: otherCA.path}, "db.example", goodCert, "Untrusted Server Certificate"},
		{"verify-ca expired", TLSConfig{Mode: TLSVerifyCA, CAPath: ca.path}, "db.example", expiredCert, "Server Certificate Expired"},
		{"require skips verification", TLSConfig{Mode: TLSRequire, CAPath: otherCA.path}, "other.example", expiredCert, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tc, err := BuildTLSConfig(tt.cfg, tt.serverName)
			if err != nil {
				t.Fatalf("BuildTLSConfig: %v", err)
			}
			err = handshake(t, tt.cert, nil, tc)
			if tt.wantTitle == "" {
				if err != nil {
					t.Fatalf("expected handshake to succeed, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected handshake to fail")
			}
			info := CategorizeConnectionError(err)
			if info.Category != ErrCategoryTLS || info.Title != tt.wantTitle {
				t.Errorf("got %s/%q (%v), want TLS/%q", info.Category, info.Title, err, tt.wantTitle)
			}
		})
	}
}

func TestTLS_MutualClientCertificate(t *testing.T) {
	dir := t.TempDir()
	ca := newTestCA(t, dir, "ca")
	serverCert, _, _ := ca.issue(t, dir, "server", []string{"db.example"}, time.Now().Add(time.Hour), false)
	_, clientCertPath, clientKeyPath := ca.issue(t, dir, "client", nil, time.Now().Add(time.Hour), true)
	pool := x509.NewCertPool()
	pool.AddCert(ca.cert)

	tc, err := BuildTLSConfig(TLSConfig{Mode: TLSVerifyFull, CAPath: ca.path, CertPath: clientCertPath, KeyPath: clientKeyPath}, "db.example")
	if err != nil {
		t.Fatal(err)
	}
	if len(tc.Certificates) != 1 {
		t.Fatalf("expected client certificate to be loaded, got %d", len(tc.Certificates))
	}
	if err := handshake(t, serverCert, pool, tc); err != nil {
		t.Fatalf("mutual TLS handshake failed: %v", err)
	}

	// Without a client certificate the server must reject the connection.
	noClient, _ := BuildTLSConfig(TLSConfig{Mode: TLSVerifyFull, CAPath: ca.path}, "db.example")
	if err := handshake(t, serverCert, pool, noClient); err == nil {
		t.Fatal("expected handshake without a client certificate to fail")
	}
}

func TestBuildTLSConfig_FileErrors(t *testing.T) {
	dir := t.TempDir()
	ca := newTestCA(t, dir, "ca")
	_, certPath, _ := ca.issue(t, dir, "client", nil, time.Now().Add(time.Hour), true)
	_, _, otherKeyPath := ca.issue(t, dir, "other", nil, time.Now().Add(time.Hour), true)
	notPEM := filepath.Join(dir, "not.pem")
	if err := os.WriteFile(notPEM, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		cfg       TLSConfig
		wantStage string
		wantTitle string
	}{
		{"missing CA file", TLSConfig{Mode: TLSVerifyCA, CAPath: filepath.Join(dir, "nope.pem")}, TLSStageCA, "CA Certificate Error"},
		{"CA file not PEM", TLSConfig{Mode: TLSVerifyFull, CAPath: notPEM}, TLSStageCA, "CA Certificate Error"},
		{"cert without key", TLSConfig{Mode: TLSRequire, CertPath: certPath}, TLSStageCert, "Client Certificate Error"},
		{"mismatched key", TLSConfig{Mode: TLSRequire, CertPath: certPath, KeyPath: otherKeyPath}, TLSStageCert, "Client Certificate Error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := BuildTLSConfig(tt.cfg, "db.example")
			var cfgErr *TLSConfigError
			if !errors.As(err, &cfgErr) || cfgErr.Stage != tt.wantStage {
				t.Fatalf("expected TLSConfigError stage %q, got %v", tt.wantStage, err)
			}
			if info := CategorizeConnectionError(err); info.Title != tt.wantTitle {
				t.Errorf("title = %q, want %q", info.Title, tt.wantTitle)
			}
		})
	}

	// Require ignores the CA file entirely, so a bad path is not an error there.
	if _, err := BuildTLSConfig(TLSConfig{Mode: TLSRequire, CAPath: filepath.Join(dir, "nope.pem")}, "db.example"); err != nil {
		t.Errorf("Require should ignore CA File, got %v", err)
	}
}

func TestOpenTLSFor_DSNAndDeregister(t *testing.T) {
	cfg := DefaultConnectConfig("app", "pw", "db.example", "3306")
	if reg, err := openTLSFor(&cfg); reg != nil || err != nil || strings.Contains(BuildDSN(cfg), "tls=") {
		t.Fatalf("expected no TLS when unset; got %v, %v, %s", reg, err, BuildDSN(cfg))
	}

	cfg.TLS = &TLSConfig{Mode: TLSRequire}
	reg, err := openTLSFor(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	dsn := BuildDSN(cfg)
	if !strings.Contains(dsn, "tls="+reg.Name()) || !strings.HasPrefix(reg.Name(), tlsConfigPrefix) {
		t.Fatalf("expected DSN to reference %q, got %s", reg.Name(), dsn)
	}
	if _, err := mysql.ParseDSN(dsn); err != nil {
		t.Fatalf("registered TLS config should parse: %v", err)
	}

	_ = reg.Close()
	_ = reg.Close() // idempotent
	if _, err := mysql.ParseDSN(dsn); err == nil {
		t.Fatal("expected DSN to fail parsing after the TLS config was deregistered")
	}
	var nilReg *TLSRegistration
	if nilReg.Name() != "" || nilReg.Close() != nil {
		t.Error("nil registration must be safe")
	}
}

func TestCategorizeConnectionError_ServerSideTLS(t *testing.T) {
	info := CategorizeConnectionError(&mysql.MySQLError{Number: 3159, Message: "Connections using insecure transport are prohibited"})
	if info.Category != ErrCategoryTLS || info.Title != "Server Requires SSL / TLS" {
		t.Errorf("3159: got %s/%q", info.Category, info.Title)
	}
	info = CategorizeConnectionError(mysql.ErrNoTLS)
	if info.Category != ErrCategoryTLS || info.Title != "Server Does Not Support SSL / TLS" {
		t.Errorf("ErrNoTLS: got %s/%q", info.Category, info.Title)
	}
	info = CategorizeConnectionError(errors.New("remote error: tls: bad certificate"))
	if info.Title != "SSL / TLS Handshake Failed" {
		t.Errorf("handshake: got %q", info.Title)
	}
	// Non-TLS errors keep their old categories.
	if info := CategorizeConnectionError(errors.New("dial tcp: connection refused")); info.Category != ErrCategoryRefused {
		t.Errorf("refused: got %s", info.Category)
	}
}
