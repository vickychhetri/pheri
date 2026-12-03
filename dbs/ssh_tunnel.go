// dbs/ssh_tunnel.go
package dbs

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const (
	// DefaultSSHPort is the standard SSH port used when a profile leaves it blank.
	DefaultSSHPort = "22"
	// DefaultSSHTimeout bounds TCP dial + SSH handshake to the bastion.
	DefaultSSHTimeout = 10 * time.Second
	// SSHKeepaliveInterval controls how often keepalive@openssh.com is sent.
	SSHKeepaliveInterval = 30 * time.Second
	// sshNetworkPrefix prefixes the per-tunnel network name registered with the MySQL driver.
	sshNetworkPrefix = "pheri-ssh-"
)

// SSH tunnel failure stages, used for error categorization.
const (
	SSHStageConfig  = "config"
	SSHStageDial    = "dial"
	SSHStageAuth    = "auth"
	SSHStageHostKey = "hostkey"
)

// SSHConfig describes a bastion host used to reach a private MySQL server.
type SSHConfig struct {
	Enabled        bool
	Host           string
	Port           string
	User           string
	Password       string
	KeyPath        string
	KeyPassphrase  string
	KnownHostsPath string // defaults to ~/.ssh/known_hosts
}

// Addr returns host:port of the bastion, applying the default port.
func (c SSHConfig) Addr() string {
	port := strings.TrimSpace(c.Port)
	if port == "" {
		port = DefaultSSHPort
	}
	return net.JoinHostPort(strings.TrimSpace(c.Host), port)
}

// SSHTunnelError wraps a tunnel failure with the stage at which it occurred.
type SSHTunnelError struct {
	Stage string
	Err   error
}

func (e *SSHTunnelError) Error() string {
	return fmt.Sprintf("ssh tunnel (%s): %v", e.Stage, e.Err)
}

func (e *SSHTunnelError) Unwrap() error { return e.Err }

// HostKeyMismatchError is returned when the bastion presents a key that differs
// from the one recorded in known_hosts.
type HostKeyMismatchError struct {
	Host           string
	KnownHostsPath string
	Line           int
}

func (e *HostKeyMismatchError) Error() string {
	return fmt.Sprintf("host key for %s does not match %s:%d", e.Host, e.KnownHostsPath, e.Line)
}

// SSHTunnel is a live SSH client connection whose dialer is registered with the MySQL driver.
type SSHTunnel struct {
	client    *ssh.Client
	network   string
	stop      chan struct{}
	closeOnce sync.Once
	closeErr  error
}

var (
	tunnelCounter  uint64
	knownHostsMu   sync.Mutex
	errNoSSHAuth   = errors.New("no SSH authentication method provided (set a password and/or a private key file)")
	errNoSSHTarget = errors.New("SSH host and user are required")
)

// Network returns the network name to use in a MySQL DSN (e.g. user:pass@pheri-ssh-1(host:3306)/).
func (t *SSHTunnel) Network() string {
	if t == nil {
		return ""
	}
	return t.network
}

// Close deregisters the dialer and closes the SSH client. Safe to call multiple times and on nil.
func (t *SSHTunnel) Close() error {
	if t == nil {
		return nil
	}
	t.closeOnce.Do(func() {
		mysql.DeregisterDialContext(t.network)
		close(t.stop)
		t.closeErr = t.client.Close()
	})
	return t.closeErr
}

// OpenSSHTunnel connects to the bastion and registers a MySQL dial network that forwards
// connections through it. The MySQL address is resolved and dialled from the bastion side.
func OpenSSHTunnel(ctx context.Context, cfg SSHConfig, timeout time.Duration) (*SSHTunnel, error) {
	if strings.TrimSpace(cfg.Host) == "" || strings.TrimSpace(cfg.User) == "" {
		return nil, &SSHTunnelError{Stage: SSHStageConfig, Err: errNoSSHTarget}
	}
	if timeout <= 0 {
		timeout = DefaultSSHTimeout
	}

	auths, err := buildSSHAuthMethods(cfg)
	if err != nil {
		return nil, &SSHTunnelError{Stage: SSHStageConfig, Err: err}
	}

	knownHostsPath, err := resolveKnownHostsPath(cfg.KnownHostsPath)
	if err != nil {
		return nil, &SSHTunnelError{Stage: SSHStageConfig, Err: err}
	}
	var hostKeyErr error
	hostKeyCB, err := acceptNewHostKeyCallback(knownHostsPath, &hostKeyErr)
	if err != nil {
		return nil, &SSHTunnelError{Stage: SSHStageConfig, Err: err}
	}

	addr := cfg.Addr()
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var d net.Dialer
	conn, err := d.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		return nil, &SSHTunnelError{Stage: SSHStageDial, Err: err}
	}

	deadline, _ := dialCtx.Deadline()
	_ = conn.SetDeadline(deadline)

	clientCfg := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            auths,
		HostKeyCallback: hostKeyCB,
		Timeout:         timeout,
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, clientCfg)
	if err != nil {
		_ = conn.Close()
		if hostKeyErr != nil {
			return nil, &SSHTunnelError{Stage: SSHStageHostKey, Err: hostKeyErr}
		}
		stage := SSHStageDial
		if strings.Contains(err.Error(), "unable to authenticate") {
			stage = SSHStageAuth
		}
		return nil, &SSHTunnelError{Stage: stage, Err: err}
	}
	_ = conn.SetDeadline(time.Time{})

	client := ssh.NewClient(sshConn, chans, reqs)
	t := &SSHTunnel{
		client:  client,
		network: fmt.Sprintf("%s%d", sshNetworkPrefix, atomic.AddUint64(&tunnelCounter, 1)),
		stop:    make(chan struct{}),
	}

	mysql.RegisterDialContext(t.network, t.DialContext)

	go t.keepalive()
	return t, nil
}

// DialContext opens a connection to addr from the bastion side of the tunnel. An absolute
// path is dialled as a Unix domain socket on the bastion (PHERI-22); anything else as TCP.
func (t *SSHTunnel) DialContext(ctx context.Context, addr string) (net.Conn, error) {
	if strings.HasPrefix(addr, "/") {
		return t.client.DialContext(ctx, "unix", addr)
	}
	return t.client.DialContext(ctx, "tcp", addr)
}

func (t *SSHTunnel) keepalive() {
	ticker := time.NewTicker(SSHKeepaliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-t.stop:
			return
		case <-ticker.C:
			if _, _, err := t.client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
				return
			}
		}
	}
}

func buildSSHAuthMethods(cfg SSHConfig) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod

	if keyPath := strings.TrimSpace(cfg.KeyPath); keyPath != "" {
		signer, err := loadPrivateKey(expandHome(keyPath), cfg.KeyPassphrase)
		if err != nil {
			return nil, err
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if cfg.Password != "" {
		methods = append(methods, ssh.Password(cfg.Password))
	}
	if len(methods) == 0 {
		return nil, errNoSSHAuth
	}
	return methods, nil
}

func loadPrivateKey(path, passphrase string) (ssh.Signer, error) {
	pemBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read private key %s: %w", path, err)
	}
	signer, err := ssh.ParsePrivateKey(pemBytes)
	if err == nil {
		return signer, nil
	}
	var missing *ssh.PassphraseMissingError
	if !errors.As(err, &missing) {
		return nil, fmt.Errorf("cannot parse private key %s: %w", path, err)
	}
	if passphrase == "" {
		return nil, fmt.Errorf("private key %s is encrypted; a key passphrase is required", path)
	}
	signer, err = ssh.ParsePrivateKeyWithPassphrase(pemBytes, []byte(passphrase))
	if err != nil {
		return nil, fmt.Errorf("cannot decrypt private key %s (wrong passphrase?): %w", path, err)
	}
	return signer, nil
}

func resolveKnownHostsPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot locate home directory for known_hosts: %w", err)
		}
		path = filepath.Join(home, ".ssh", "known_hosts")
	}
	path = expandHome(path)

	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", fmt.Errorf("cannot create %s: %w", filepath.Dir(path), err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0600)
	if err != nil {
		return "", fmt.Errorf("cannot open known_hosts %s: %w", path, err)
	}
	_ = f.Close()
	return path, nil
}

// acceptNewHostKeyCallback implements OpenSSH's StrictHostKeyChecking=accept-new:
// unknown hosts are trusted and recorded; changed keys are rejected.
// Any rejection is also stored in *outErr so callers can recover it regardless of how
// the ssh package wraps callback errors.
func acceptNewHostKeyCallback(path string, outErr *error) (ssh.HostKeyCallback, error) {
	base, err := knownhosts.New(path)
	if err != nil {
		return nil, fmt.Errorf("cannot parse known_hosts %s: %w", path, err)
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		err := base(hostname, remote, key)
		if err == nil {
			return nil
		}
		var keyErr *knownhosts.KeyError
		if errors.As(err, &keyErr) {
			if len(keyErr.Want) == 0 {
				if appendErr := appendKnownHost(path, hostname, key); appendErr != nil {
					*outErr = appendErr
					return appendErr
				}
				return nil
			}
			mismatch := &HostKeyMismatchError{
				Host:           hostname,
				KnownHostsPath: keyErr.Want[0].Filename,
				Line:           keyErr.Want[0].Line,
			}
			*outErr = mismatch
			return mismatch
		}
		*outErr = err
		return err
	}, nil
}

func appendKnownHost(path, hostname string, key ssh.PublicKey) error {
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return fmt.Errorf("cannot record host key in %s: %w", path, err)
	}
	defer f.Close()
	line := knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key)
	if _, err := f.WriteString(line + "\n"); err != nil {
		return fmt.Errorf("cannot record host key in %s: %w", path, err)
	}
	return nil
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}
