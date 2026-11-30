// dbs/ssh_tunnel_test.go
package dbs

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// --- in-process SSH bastion -------------------------------------------------

type testBastion struct {
	addr     string
	hostKey  ssh.Signer
	password string
	authKey  ssh.PublicKey
}

func newSigner(t *testing.T) (ssh.Signer, ed25519.PrivateKey) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	return signer, priv
}

// startBastion runs a minimal SSH server that supports password / public-key auth and
// forwards direct-tcpip channels (what ssh.Client.Dial uses) to the requested address.
func startBastion(t *testing.T, password string, authKey ssh.PublicKey) *testBastion {
	t.Helper()
	hostKey, _ := newSigner(t)
	b := &testBastion{hostKey: hostKey, password: password, authKey: authKey}

	cfg := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if b.password != "" && string(pw) == b.password {
				return nil, nil
			}
			return nil, errors.New("bad password")
		},
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if b.authKey != nil && bytes.Equal(key.Marshal(), b.authKey.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("unknown key")
		},
	}
	cfg.AddHostKey(hostKey)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	b.addr = ln.Addr().String()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSSHConn(conn, cfg)
		}
	}()
	return b
}

func serveSSHConn(conn net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		_ = conn.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	for newCh := range chans {
		if newCh.ChannelType() != "direct-tcpip" {
			_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		var payload struct {
			Host     string
			Port     uint32
			OrigHost string
			OrigPort uint32
		}
		if err := ssh.Unmarshal(newCh.ExtraData(), &payload); err != nil {
			_ = newCh.Reject(ssh.ConnectionFailed, "bad payload")
			continue
		}
		target, err := net.Dial("tcp", net.JoinHostPort(payload.Host, strconv.Itoa(int(payload.Port))))
		if err != nil {
			_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}
		ch, chReqs, err := newCh.Accept()
		if err != nil {
			_ = target.Close()
			continue
		}
		go ssh.DiscardRequests(chReqs)
		go func() {
			_, _ = io.Copy(ch, target)
			_ = ch.CloseWrite()
		}()
		go func() {
			_, _ = io.Copy(target, ch)
			_ = target.Close()
		}()
	}
}

func (b *testBastion) sshConfig(t *testing.T) SSHConfig {
	host, port, _ := net.SplitHostPort(b.addr)
	return SSHConfig{
		Enabled:        true,
		Host:           host,
		Port:           port,
		User:           "tester",
		KnownHostsPath: filepath.Join(t.TempDir(), "known_hosts"),
	}
}

// startEcho starts a TCP echo server standing in for a private database host.
func startEcho(t *testing.T) (string, *int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var accepted int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			atomic.AddInt32(&accepted, 1)
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return ln.Addr().String(), &accepted
}

func openTunnel(t *testing.T, cfg SSHConfig) *SSHTunnel {
	t.Helper()
	tunnel, err := OpenSSHTunnel(context.Background(), cfg, 5*time.Second)
	if err != nil {
		t.Fatalf("OpenSSHTunnel: %v", err)
	}
	t.Cleanup(func() { _ = tunnel.Close() })
	return tunnel
}

func assertEcho(t *testing.T, tunnel *SSHTunnel, addr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := tunnel.DialContext(ctx, addr)
	if err != nil {
		t.Fatalf("dial through tunnel: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	msg := []byte("SELECT 1 via bastion")
	if _, err := conn.Write(msg); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, msg) {
		t.Fatalf("echo mismatch: got %q want %q", got, msg)
	}
}

func tunnelStage(t *testing.T, err error) string {
	t.Helper()
	var tErr *SSHTunnelError
	if !errors.As(err, &tErr) {
		t.Fatalf("expected *SSHTunnelError, got %T: %v", err, err)
	}
	return tErr.Stage
}

// --- tests -----------------------------------------------------------------

func TestSSHTunnel_PasswordAuthForwardsTraffic(t *testing.T) {
	bastion := startBastion(t, "s3cret", nil)
	echoAddr, _ := startEcho(t)

	cfg := bastion.sshConfig(t)
	cfg.Password = "s3cret"
	tunnel := openTunnel(t, cfg)

	if !strings.HasPrefix(tunnel.Network(), sshNetworkPrefix) {
		t.Errorf("unexpected network name %q", tunnel.Network())
	}
	assertEcho(t, tunnel, echoAddr)
}

func TestSSHTunnel_RegistersAndDeregistersMySQLDialer(t *testing.T) {
	bastion := startBastion(t, "pw", nil)
	targetAddr, accepted := startEcho(t)

	cfg := bastion.sshConfig(t)
	cfg.Password = "pw"
	tunnel, err := OpenSSHTunnel(context.Background(), cfg, 5*time.Second)
	if err != nil {
		t.Fatalf("OpenSSHTunnel: %v", err)
	}

	host, port, _ := net.SplitHostPort(targetAddr)
	dbCfg := DefaultConnectConfig("u", "p", host, port)
	dbCfg.Network = tunnel.Network()
	dbCfg.DialTimeout = 2 * time.Second
	dbCfg.ReadTimeout = 500 * time.Millisecond

	ping := func() error {
		db, err := sql.Open("mysql", BuildDSN(dbCfg))
		if err != nil {
			t.Fatalf("sql.Open: %v", err)
		}
		defer db.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return db.PingContext(ctx)
	}

	// The echo server is not MySQL, so Ping fails, but the driver must have dialled through
	// the tunnel (the target saw a connection) rather than rejecting the network name.
	if err := ping(); err != nil && strings.Contains(err.Error(), "unknown network") {
		t.Fatalf("tunnel network was not registered: %v", err)
	}
	if atomic.LoadInt32(accepted) == 0 {
		t.Fatalf("expected the MySQL driver to reach the target through the tunnel")
	}

	if err := tunnel.Close(); err != nil {
		t.Logf("close: %v", err)
	}
	if err := tunnel.Close(); err != nil {
		t.Logf("second close: %v", err) // must not panic
	}
	err = ping()
	if err == nil || !strings.Contains(err.Error(), "unknown network") {
		t.Fatalf("expected 'unknown network' after Close, got %v", err)
	}
}

func TestSSHTunnel_EncryptedKeyFileAuth(t *testing.T) {
	clientSigner, clientPriv := newSigner(t)
	bastion := startBastion(t, "", clientSigner.PublicKey())
	echoAddr, _ := startEcho(t)

	block, err := ssh.MarshalPrivateKeyWithPassphrase(clientPriv, "test", []byte("open sesame"))
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	cfg := bastion.sshConfig(t)
	cfg.KeyPath = keyPath

	// Missing passphrase -> key error at config stage.
	_, err = OpenSSHTunnel(context.Background(), cfg, 5*time.Second)
	if err == nil {
		t.Fatal("expected error for encrypted key without passphrase")
	}
	if stage := tunnelStage(t, err); stage != SSHStageConfig {
		t.Errorf("expected stage %q, got %q", SSHStageConfig, stage)
	}
	if info := CategorizeConnectionError(err); info.Title != "SSH Key Error" || info.Category != ErrCategorySSH {
		t.Errorf("unexpected categorization: %+v", info)
	}

	// Correct passphrase -> success.
	cfg.KeyPassphrase = "open sesame"
	tunnel := openTunnel(t, cfg)
	assertEcho(t, tunnel, echoAddr)
}

func TestSSHTunnel_UnencryptedKeyFileAuth(t *testing.T) {
	clientSigner, clientPriv := newSigner(t)
	bastion := startBastion(t, "", clientSigner.PublicKey())

	block, err := ssh.MarshalPrivateKey(clientPriv, "test")
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	cfg := bastion.sshConfig(t)
	cfg.KeyPath = keyPath
	openTunnel(t, cfg)
}

func TestSSHTunnel_WrongPasswordIsAuthError(t *testing.T) {
	bastion := startBastion(t, "right", nil)
	cfg := bastion.sshConfig(t)
	cfg.Password = "wrong"

	_, err := OpenSSHTunnel(context.Background(), cfg, 5*time.Second)
	if err == nil {
		t.Fatal("expected auth failure")
	}
	if stage := tunnelStage(t, err); stage != SSHStageAuth {
		t.Errorf("expected stage %q, got %q (%v)", SSHStageAuth, stage, err)
	}
	info := CategorizeConnectionError(err)
	if info.Title != "SSH Authentication Failed" || info.Hint == "" {
		t.Errorf("unexpected categorization: %+v", info)
	}
}

func TestSSHTunnel_KnownHostsAcceptNewThenMismatch(t *testing.T) {
	bastion := startBastion(t, "pw", nil)
	cfg := bastion.sshConfig(t)
	cfg.Password = "pw"

	// First connection: unknown host is trusted and recorded.
	first := openTunnel(t, cfg)
	_ = first.Close()

	data, err := os.ReadFile(cfg.KnownHostsPath)
	if err != nil {
		t.Fatalf("read known_hosts: %v", err)
	}
	wantLine := knownhosts.Line([]string{knownhosts.Normalize(bastion.addr)}, bastion.hostKey.PublicKey())
	if !strings.Contains(string(data), wantLine) {
		t.Fatalf("known_hosts missing accepted key.\nwant line: %s\ngot: %s", wantLine, data)
	}

	// Second connection with the recorded key succeeds without adding a duplicate line.
	second := openTunnel(t, cfg)
	_ = second.Close()
	data2, _ := os.ReadFile(cfg.KnownHostsPath)
	if strings.Count(string(data2), wantLine) != 1 {
		t.Errorf("expected exactly one known_hosts entry, got:\n%s", data2)
	}

	// Replace the recorded key with a different one -> mismatch must block the connection.
	other, _ := newSigner(t)
	forged := knownhosts.Line([]string{knownhosts.Normalize(bastion.addr)}, other.PublicKey())
	if err := os.WriteFile(cfg.KnownHostsPath, []byte(forged+"\n"), 0600); err != nil {
		t.Fatalf("write forged known_hosts: %v", err)
	}
	_, err = OpenSSHTunnel(context.Background(), cfg, 5*time.Second)
	if err == nil {
		t.Fatal("expected host key mismatch error")
	}
	if stage := tunnelStage(t, err); stage != SSHStageHostKey {
		t.Errorf("expected stage %q, got %q (%v)", SSHStageHostKey, stage, err)
	}
	var mismatch *HostKeyMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("expected *HostKeyMismatchError, got %v", err)
	}
	if info := CategorizeConnectionError(err); info.Title != "SSH Host Key Mismatch" {
		t.Errorf("unexpected categorization: %+v", info)
	}
}

func TestSSHTunnel_UnreachableBastion(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // nothing listens here any more

	host, port, _ := net.SplitHostPort(addr)
	cfg := SSHConfig{Enabled: true, Host: host, Port: port, User: "u", Password: "p",
		KnownHostsPath: filepath.Join(t.TempDir(), "known_hosts")}

	_, err = OpenSSHTunnel(context.Background(), cfg, 2*time.Second)
	if err == nil {
		t.Fatal("expected dial failure")
	}
	if stage := tunnelStage(t, err); stage != SSHStageDial {
		t.Errorf("expected stage %q, got %q", SSHStageDial, stage)
	}
	if info := CategorizeConnectionError(err); info.Title != "Bastion Unreachable" {
		t.Errorf("unexpected categorization: %+v", info)
	}
}

func TestSSHTunnel_ConfigValidation(t *testing.T) {
	kh := filepath.Join(t.TempDir(), "known_hosts")
	cases := []SSHConfig{
		{Enabled: true, User: "u", Password: "p", KnownHostsPath: kh},                   // no host
		{Enabled: true, Host: "h", Password: "p", KnownHostsPath: kh},                   // no user
		{Enabled: true, Host: "h", User: "u", KnownHostsPath: kh},                       // no auth
		{Enabled: true, Host: "h", User: "u", KeyPath: "/nope/key", KnownHostsPath: kh}, // missing key
	}
	for i, c := range cases {
		_, err := OpenSSHTunnel(context.Background(), c, time.Second)
		if err == nil {
			t.Errorf("case %d: expected config error", i)
			continue
		}
		if stage := tunnelStage(t, err); stage != SSHStageConfig {
			t.Errorf("case %d: expected config stage, got %q", i, stage)
		}
	}
}

func TestSSHTunnel_NilCloseIsSafe(t *testing.T) {
	var tunnel *SSHTunnel
	if err := tunnel.Close(); err != nil {
		t.Errorf("nil Close returned %v", err)
	}
	if tunnel.Network() != "" {
		t.Errorf("nil Network should be empty")
	}
}

func TestBuildDSN_UsesCustomNetwork(t *testing.T) {
	cfg := DefaultConnectConfig("app", "pw", "mydb.internal", "3306")
	if dsn := BuildDSN(cfg); !strings.Contains(dsn, "@tcp(mydb.internal:3306)") {
		t.Errorf("expected tcp network by default, got %s", dsn)
	}
	cfg.Network = "pheri-ssh-42"
	if dsn := BuildDSN(cfg); !strings.Contains(dsn, "@pheri-ssh-42(mydb.internal:3306)") {
		t.Errorf("expected custom network in DSN, got %s", dsn)
	}
}

func TestSSHConfig_AddrDefaultsPort(t *testing.T) {
	if got := (SSHConfig{Host: "bastion"}).Addr(); got != "bastion:22" {
		t.Errorf("expected default port 22, got %s", got)
	}
	if got := (SSHConfig{Host: "bastion", Port: "2222"}).Addr(); got != "bastion:2222" {
		t.Errorf("expected port 2222, got %s", got)
	}
}

func TestSSHTunnel_DatabaseUnreachableFromBastion(t *testing.T) {
	bastion := startBastion(t, "pw", nil)
	cfg := bastion.sshConfig(t)
	cfg.Password = "pw"
	tunnel := openTunnel(t, cfg)

	// A port nothing listens on: the bastion rejects the forward.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	deadAddr := ln.Addr().String()
	_ = ln.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = tunnel.DialContext(ctx, deadAddr)
	if err == nil {
		t.Fatal("expected forward to be rejected")
	}
	info := CategorizeConnectionError(err)
	if info.Title != "Database Unreachable From Bastion" || info.Category != ErrCategorySSH {
		t.Errorf("unexpected categorization for %v: %+v", err, info)
	}
}
