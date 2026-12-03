// dbs/tls.go
package dbs

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/go-sql-driver/mysql"
)

// TLSMode selects how strictly the MySQL server's certificate is checked.
type TLSMode string

const (
	TLSDisable    TLSMode = "Disable"
	TLSRequire    TLSMode = "Require"
	TLSVerifyCA   TLSMode = "Verify-CA"
	TLSVerifyFull TLSMode = "Verify-Full"
)

// TLSModes lists every mode in the order shown to the user.
var TLSModes = []TLSMode{TLSDisable, TLSRequire, TLSVerifyCA, TLSVerifyFull}

// TLS failure stages, used for error categorization.
const (
	TLSStageConfig = "config"
	TLSStageCA     = "ca"
	TLSStageCert   = "cert"
)

const tlsConfigPrefix = "pheri-tls-"

var tlsCounter uint64

// ParseTLSMode maps user/profile text (case-insensitive, "verify_ca" etc. accepted) to a mode.
// Unknown or empty values map to TLSDisable.
func ParseTLSMode(s string) TLSMode {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "_", "-"))
	for _, m := range TLSModes {
		if strings.ToLower(string(m)) == norm {
			return m
		}
	}
	return TLSDisable
}

// TLSConfig describes the SSL/TLS settings for a MySQL connection.
type TLSConfig struct {
	Mode     TLSMode
	CAPath   string // PEM CA bundle; blank = operating-system trust store
	CertPath string // PEM client certificate (mutual TLS); optional
	KeyPath  string // unencrypted PEM private key for CertPath
}

// Enabled reports whether the connection should be encrypted.
func (c *TLSConfig) Enabled() bool {
	return c != nil && ParseTLSMode(string(c.Mode)) != TLSDisable
}

// TLSConfigError wraps a failure to load certificate material with the stage it occurred at.
type TLSConfigError struct {
	Stage string
	Err   error
}

func (e *TLSConfigError) Error() string {
	return fmt.Sprintf("ssl/tls (%s): %v", e.Stage, e.Err)
}

func (e *TLSConfigError) Unwrap() error { return e.Err }

// BuildTLSConfig turns the user's settings into a *tls.Config for the given server name.
// It returns (nil, nil) when TLS is disabled.
func BuildTLSConfig(cfg TLSConfig, serverName string) (*tls.Config, error) {
	mode := ParseTLSMode(string(cfg.Mode))
	if mode == TLSDisable {
		return nil, nil
	}

	tc := &tls.Config{MinVersion: tls.VersionTLS12}

	certPath := strings.TrimSpace(cfg.CertPath)
	keyPath := strings.TrimSpace(cfg.KeyPath)
	if (certPath == "") != (keyPath == "") {
		return nil, &TLSConfigError{Stage: TLSStageCert, Err: errors.New("client certificate and client key must be provided together")}
	}
	if certPath != "" {
		pair, err := tls.LoadX509KeyPair(expandHome(certPath), expandHome(keyPath))
		if err != nil {
			return nil, &TLSConfigError{Stage: TLSStageCert, Err: err}
		}
		tc.Certificates = []tls.Certificate{pair}
	}

	var roots *x509.CertPool
	if caPath := strings.TrimSpace(cfg.CAPath); caPath != "" && mode != TLSRequire {
		pem, err := os.ReadFile(expandHome(caPath))
		if err != nil {
			return nil, &TLSConfigError{Stage: TLSStageCA, Err: err}
		}
		roots = x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, &TLSConfigError{Stage: TLSStageCA, Err: fmt.Errorf("no PEM certificates found in %s", caPath)}
		}
	}

	switch mode {
	case TLSRequire:
		tc.InsecureSkipVerify = true
	case TLSVerifyCA:
		// Go has no "verify chain but not hostname" switch: disable the built-in check
		// and verify the chain ourselves without a DNSName.
		tc.InsecureSkipVerify = true
		tc.VerifyConnection = func(cs tls.ConnectionState) error {
			return verifyChainOnly(cs, roots)
		}
	case TLSVerifyFull:
		tc.RootCAs = roots
		tc.ServerName = serverName
	}
	return tc, nil
}

func verifyChainOnly(cs tls.ConnectionState, roots *x509.CertPool) error {
	if len(cs.PeerCertificates) == 0 {
		return errors.New("server presented no certificate")
	}
	inter := x509.NewCertPool()
	for _, c := range cs.PeerCertificates[1:] {
		inter.AddCert(c)
	}
	_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: inter,
	})
	return err
}

// TLSRegistration is a tls.Config registered with the MySQL driver under a unique name.
type TLSRegistration struct {
	name      string
	closeOnce sync.Once
}

// Name returns the value for the DSN tls= parameter ("" on nil).
func (r *TLSRegistration) Name() string {
	if r == nil {
		return ""
	}
	return r.name
}

// Close deregisters the config. Safe to call multiple times and on nil.
func (r *TLSRegistration) Close() error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() { mysql.DeregisterTLSConfig(r.name) })
	return nil
}

// RegisterTLS builds and registers a tls.Config. Returns (nil, nil) when TLS is disabled.
func RegisterTLS(cfg TLSConfig, serverName string) (*TLSRegistration, error) {
	tc, err := BuildTLSConfig(cfg, serverName)
	if err != nil || tc == nil {
		return nil, err
	}
	name := fmt.Sprintf("%s%d", tlsConfigPrefix, atomic.AddUint64(&tlsCounter, 1))
	if err := mysql.RegisterTLSConfig(name, tc); err != nil {
		return nil, &TLSConfigError{Stage: TLSStageConfig, Err: err}
	}
	return &TLSRegistration{name: name}, nil
}

// categorizeTLSError maps certificate/handshake failures to user-facing diagnostics.
// ok is false when err is not TLS related.
func categorizeTLSError(err error, info ConnectionErrorInfo) (ConnectionErrorInfo, bool) {
	info.Category = ErrCategoryTLS

	var cfgErr *TLSConfigError
	var hostErr x509.HostnameError
	var authErr x509.UnknownAuthorityError
	var invalidErr x509.CertificateInvalidError
	switch {
	case errors.As(err, &cfgErr):
		info.Message = cfgErr.Err.Error()
		switch cfgErr.Stage {
		case TLSStageCA:
			info.Title = "CA Certificate Error"
			info.Hint = "Check the CA File path points to a readable PEM file (it starts with -----BEGIN CERTIFICATE-----)."
		case TLSStageCert:
			info.Title = "Client Certificate Error"
			info.Hint = "Client Cert and Client Key must both be set, be matching PEM files, and the key must not be password-protected."
		default:
			info.Title = "SSL / TLS Configuration Error"
			info.Hint = "Review the SSL / TLS settings in the connection form."
		}
	case errors.As(err, &hostErr):
		info.Title = "Certificate Hostname Mismatch"
		info.Message = fmt.Sprintf("The server's certificate is not valid for the name %q.", hostErr.Host)
		info.Hint = "Connect using a host name listed in the certificate, or switch SSL / TLS Mode to Verify-CA."
	case errors.As(err, &authErr):
		info.Title = "Untrusted Server Certificate"
		info.Message = "The server's certificate was not signed by a trusted Certificate Authority."
		info.Hint = "Set CA File to your provider's CA bundle (e.g. the AWS RDS global-bundle.pem), or use Require mode to encrypt without verifying."
	case errors.As(err, &invalidErr):
		info.Title = "Invalid Server Certificate"
		if invalidErr.Reason == x509.Expired {
			info.Title = "Server Certificate Expired"
		}
		info.Message = invalidErr.Error()
		info.Hint = "Ask the database administrator to renew the server certificate, or check this computer's date and time."
	case errors.Is(err, mysql.ErrNoTLS):
		info.Title = "Server Does Not Support SSL / TLS"
		info.Message = "Encryption was requested but the MySQL server has SSL/TLS turned off."
		info.Hint = "Set SSL / TLS Mode to Disable, or enable SSL on the server."
	case strings.Contains(strings.ToLower(err.Error()), "tls:"):
		info.Title = "SSL / TLS Handshake Failed"
		info.Message = err.Error()
		info.Hint = "If the server requires a client certificate, set Client Cert and Client Key. Otherwise check the CA File and SSL / TLS Mode."
	default:
		return info, false
	}
	return info, true
}
