package dbs

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newTestSocket starts a listener on a real AF_UNIX socket (supported on Windows 10+ too)
// and returns its path.
func newTestSocket(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mysqld.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Skipf("this OS cannot create AF_UNIX sockets: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	return path
}

func TestNormalizeSocketPath(t *testing.T) {
	if got := NormalizeSocketPath("  /var/run/mysqld/mysqld.sock \t"); got != "/var/run/mysqld/mysqld.sock" {
		t.Errorf("expected surrounding space trimmed, got %q", got)
	}
	if got := NormalizeSocketPath(""); got != "" {
		t.Errorf("expected empty to stay empty, got %q", got)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	got := NormalizeSocketPath("~/mysql.sock")
	if got == "~/mysql.sock" || !strings.HasPrefix(got, home) {
		t.Errorf("expected ~ expanded under %q, got %q", home, got)
	}
}

func TestValidateSocketPath(t *testing.T) {
	dir := t.TempDir()
	regular := filepath.Join(dir, "my.cnf")
	if err := os.WriteFile(regular, []byte("[mysqld]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("real socket passes", func(t *testing.T) {
		if err := ValidateSocketPath(newTestSocket(t)); err != nil {
			t.Errorf("expected a real socket to validate, got %v", err)
		}
	})

	tests := []struct {
		name      string
		path      string
		wantStage string
		wantTitle string
	}{
		{"empty", "   ", SocketStageConfig, "Socket Configuration Error"},
		{"missing", filepath.Join(dir, "nope.sock"), SocketStageMissing, "Socket File Not Found"},
		{"directory", dir, SocketStageType, "Not a Socket File"},
		{"regular file", regular, SocketStageType, "Not a Socket File"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateSocketPath(tt.path)
			var sErr *SocketError
			if !errors.As(err, &sErr) {
				t.Fatalf("expected a *SocketError, got %v", err)
			}
			if sErr.Stage != tt.wantStage {
				t.Errorf("stage = %q, want %q", sErr.Stage, tt.wantStage)
			}
			info := CategorizeConnectionError(err)
			if info.Category != ErrCategorySocket || info.Title != tt.wantTitle {
				t.Errorf("got %s/%q, want SOCKET/%q", info.Category, info.Title, tt.wantTitle)
			}
			if info.Hint == "" {
				t.Error("expected a remediation hint")
			}
		})
	}
}

func TestBuildDSN_UnixSocket(t *testing.T) {
	socket := "/var/run/mysqld/mysqld.sock"

	t.Run("socket replaces host and port", func(t *testing.T) {
		cfg := DefaultConnectConfig("app", "pw", "ignored.example", "3307")
		cfg.SocketPath = socket
		dsn := BuildDSN(cfg)
		if !strings.Contains(dsn, "@unix("+socket+")/") {
			t.Fatalf("expected unix(%s) in DSN, got %s", socket, dsn)
		}
		for _, unwanted := range []string{"tcp(", "ignored.example", "3307"} {
			if strings.Contains(dsn, unwanted) {
				t.Errorf("DSN should not mention %q: %s", unwanted, dsn)
			}
		}
	})

	t.Run("blank and whitespace-only socket stay TCP", func(t *testing.T) {
		for _, p := range []string{"", "   "} {
			cfg := DefaultConnectConfig("app", "pw", "db.example", "3306")
			cfg.SocketPath = p
			if dsn := BuildDSN(cfg); !strings.Contains(dsn, "@tcp(db.example:3306)/") {
				t.Errorf("socket %q should stay TCP, got %s", p, dsn)
			}
		}
	})

	t.Run("socket path is trimmed", func(t *testing.T) {
		cfg := DefaultConnectConfig("app", "pw", "db.example", "3306")
		cfg.SocketPath = "  " + socket + "  "
		if dsn := BuildDSN(cfg); !strings.Contains(dsn, "@unix("+socket+")/") {
			t.Errorf("expected trimmed socket path, got %s", dsn)
		}
	})

	t.Run("SSH tunnel keeps the socket path as the address", func(t *testing.T) {
		// The tunnel network replaces "unix"; its dialer resolves the path on the bastion.
		cfg := DefaultConnectConfig("app", "pw", "db.example", "3306")
		cfg.SocketPath = socket
		cfg.Network = "pheri-ssh-4"
		if dsn := BuildDSN(cfg); !strings.Contains(dsn, "@pheri-ssh-4("+socket+")/") {
			t.Errorf("expected tunnel network with socket address, got %s", dsn)
		}
	})
}

func TestOpenTransport_ValidatesLocalSocketOnly(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.sock")

	cfg := DefaultConnectConfig("app", "pw", "db.example", "3306")
	cfg.SocketPath = missing
	if _, err := openTransport(&cfg); err == nil {
		t.Fatal("expected a bad local socket path to be rejected before dialling")
	} else if info := CategorizeConnectionError(err); info.Category != ErrCategorySocket {
		t.Errorf("expected a socket error, got %s/%q", info.Category, info.Title)
	}

	// With SSH the path belongs to the bastion, so it must not be checked locally.
	// Opening the tunnel fails first, which proves validation was skipped.
	tunnelled := DefaultConnectConfig("app", "pw", "db.example", "3306")
	tunnelled.SocketPath = missing
	tunnelled.SSH = &SSHConfig{Enabled: true, Host: "127.0.0.1", Port: "1", User: "nobody", Password: "x"}
	_, err := openTransport(&tunnelled)
	if err == nil {
		t.Fatal("expected the unreachable bastion to fail")
	}
	var sErr *SocketError
	if errors.As(err, &sErr) {
		t.Errorf("a tunnelled socket path must not be validated locally, got %v", err)
	}
	if info := CategorizeConnectionError(err); info.Category == ErrCategorySocket {
		t.Errorf("expected the bastion failure to surface, not a socket error: %q", info.Title)
	}
}

// TestConnectWithConfig_ReachesUnixSocket proves the whole path works end to end:
// ConnectConfig -> BuildDSN -> driver -> AF_UNIX dial. A fake listener stands in for mysqld,
// so the handshake fails, but the accepted connection shows the transport was used.
func TestConnectWithConfig_ReachesUnixSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mysqld.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Skipf("this OS cannot create AF_UNIX sockets: %v", err)
	}
	defer ln.Close()

	accepted := make(chan struct{}, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		accepted <- struct{}{}
		conn.Close() // no MySQL handshake: the driver will report a protocol error
	}()

	cfg := DefaultConnectConfig("app", "pw", "unused.example", "3306")
	cfg.SocketPath = path
	cfg.DialTimeout = 3 * time.Second

	if _, err := ConnectWithConfig(cfg); err == nil {
		t.Error("expected the fake server to fail the handshake")
	}

	select {
	case <-accepted:
		// The driver connected over the socket, which is what this test verifies.
	case <-time.After(5 * time.Second):
		t.Fatalf("driver never dialled the unix socket %s", path)
	}
}

func TestSocketError_Unwrap(t *testing.T) {
	inner := errors.New("boom")
	err := error(&SocketError{Stage: SocketStageMissing, Path: "/tmp/x.sock", Err: inner})
	if !errors.Is(err, inner) {
		t.Error("expected the inner error to be unwrappable")
	}
	if !strings.Contains(err.Error(), "/tmp/x.sock") || !strings.Contains(err.Error(), SocketStageMissing) {
		t.Errorf("message should name the path and stage, got %q", err.Error())
	}
}
