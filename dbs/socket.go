// dbs/socket.go
package dbs

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
)

// Unix socket failure stages, used for error categorization.
const (
	SocketStageConfig     = "config"
	SocketStageMissing    = "missing"
	SocketStageType       = "type"
	SocketStagePermission = "permission"
)

// CommonSocketPaths lists the default MySQL/MariaDB socket locations across distributions,
// shown to the user as a hint when a socket cannot be found.
var CommonSocketPaths = []string{
	"/var/run/mysqld/mysqld.sock",
	"/var/lib/mysql/mysql.sock",
	"/tmp/mysql.sock",
	"/opt/homebrew/var/run/mysql.sock",
}

// SocketError reports an unusable Unix domain socket path, tagged with the stage
// at which the problem was detected.
type SocketError struct {
	Stage string
	Path  string
	Err   error
}

func (e *SocketError) Error() string {
	return fmt.Sprintf("unix socket (%s) %q: %v", e.Stage, e.Path, e.Err)
}

func (e *SocketError) Unwrap() error { return e.Err }

// NormalizeSocketPath trims surrounding spaces and expands a leading "~".
func NormalizeSocketPath(path string) string {
	return expandHome(strings.TrimSpace(path))
}

// ValidateSocketPath pre-flights a local socket path so a wrong path produces a clear
// message instead of a raw driver error. The driver still performs the real dial.
func ValidateSocketPath(path string) error {
	p := NormalizeSocketPath(path)
	if p == "" {
		return &SocketError{Stage: SocketStageConfig, Path: p, Err: errors.New("socket path is empty")}
	}

	info, err := os.Stat(p)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return &SocketError{Stage: SocketStageMissing, Path: p, Err: errors.New("no such file")}
		case errors.Is(err, os.ErrPermission):
			return &SocketError{Stage: SocketStagePermission, Path: p, Err: err}
		default:
			return &SocketError{Stage: SocketStageMissing, Path: p, Err: err}
		}
	}

	if info.IsDir() {
		return &SocketError{Stage: SocketStageType, Path: p, Err: errors.New("path is a directory")}
	}
	// Windows 10+ supports AF_UNIX and reports ModeSocket, so this check applies everywhere.
	if info.Mode()&os.ModeSocket == 0 {
		return &SocketError{Stage: SocketStageType, Path: p, Err: errors.New("not a socket file")}
	}
	return nil
}

// categorizeSocketError maps a socket path problem to user-facing diagnostics.
func categorizeSocketError(sErr *SocketError, info ConnectionErrorInfo) ConnectionErrorInfo {
	info.Category = ErrCategorySocket
	hint := fmt.Sprintf("Common locations: %s. Run 'mysqladmin variables | grep socket' on the server to find the real path.", strings.Join(CommonSocketPaths, ", "))

	switch sErr.Stage {
	case SocketStageMissing:
		info.Title = "Socket File Not Found"
		info.Message = fmt.Sprintf("There is no socket file at %s.", sErr.Path)
		info.Hint = hint
		if runtime.GOOS == "windows" {
			info.Hint = "MySQL on Windows uses named pipes, which Pheri cannot use. Untick 'Use Unix Socket' and connect over TCP (127.0.0.1:3306) instead."
		}
	case SocketStagePermission:
		info.Title = "Socket Permission Denied"
		info.Message = fmt.Sprintf("The socket at %s exists but your user cannot access it.", sErr.Path)
		info.Hint = "Add your user to the group that owns the socket (often 'mysql'), or connect over TCP instead."
	case SocketStageType:
		info.Title = "Not a Socket File"
		info.Message = fmt.Sprintf("%s is not a Unix domain socket: %v.", sErr.Path, sErr.Err)
		info.Hint = hint
	default:
		info.Title = "Socket Configuration Error"
		info.Message = sErr.Err.Error()
		info.Hint = "Enter the full path to the MySQL socket file, for example /var/run/mysqld/mysqld.sock."
	}
	return info
}
