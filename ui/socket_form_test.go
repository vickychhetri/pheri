package ui

import (
	"mysql-tui/dbs"
	"strings"
	"testing"

	"github.com/rivo/tview"
)

func TestSocketToggle_ShowsPathAndKeepsOtherGroups(t *testing.T) {
	app := tview.NewApplication()
	form := findConnectionForm(t, app)
	cb := socketToggle(form)
	if cb == nil {
		t.Fatal("expected a socket toggle on the form")
	}

	// Expand TLS and SSH first: enabling the socket must not disturb either group.
	form.GetFormItem(formIdxTLSMode).(*tview.DropDown).SetCurrentOption(tlsModeIndex(dbs.TLSVerifyCA))
	setSSHFieldsVisible(form, true, sshFormValues{Host: "bastion.example.com", User: "ec2-user"})

	cb.SetChecked(true) // simulates the user ticking the box; tview fires the callback
	if !socketFieldVisible(form) {
		t.Fatal("expected the socket path field after ticking the box")
	}
	if !tlsFieldsVisible(form) || !sshFieldsVisible(form) {
		t.Error("expected the TLS and SSH groups to survive")
	}
	if got := formTextByLabel(form, sshHostLabel); got != "bastion.example.com" {
		t.Errorf("expected the SSH host to survive, got %q", got)
	}

	// Order: TLS fields, then socket toggle + path, then the SSH toggle.
	pathIdx := form.GetFormItemIndex(socketPathLabel)
	if socketIdx := form.GetFormItemIndex(socketToggleLabel); pathIdx != socketIdx+1 {
		t.Errorf("expected the path right after its toggle, got toggle=%d path=%d", socketIdx, pathIdx)
	}
	if sshIdx := form.GetFormItemIndex(sshToggleLabel); sshIdx < pathIdx {
		t.Errorf("expected the SSH toggle after the socket group, got ssh=%d path=%d", sshIdx, pathIdx)
	}

	form.GetFormItem(pathIdx).(*tview.InputField).SetText("/var/run/mysqld/mysqld.sock")

	// Unticking hides the field; re-ticking restores the typed path.
	cb.SetChecked(false)
	if socketFieldVisible(form) {
		t.Fatal("expected the socket path hidden after unticking")
	}
	cb.SetChecked(true)
	if got := formTextByLabel(form, socketPathLabel); got != "/var/run/mysqld/mysqld.sock" {
		t.Errorf("expected the typed socket path to survive the toggle, got %q", got)
	}
}

func TestReadConnectionForm_MapsSocket(t *testing.T) {
	app := tview.NewApplication()
	form := findConnectionForm(t, app)

	form.GetFormItem(formIdxHost).(*tview.InputField).SetText("127.0.0.1")
	form.GetFormItem(formIdxPort).(*tview.InputField).SetText("3306")
	form.GetFormItem(formIdxUser).(*tview.InputField).SetText("root")
	setSocketFieldVisible(form, true, "  /tmp/mysql.sock  ")

	data := readConnectionForm(form)
	if !data.SocketEnabled || data.SocketPath != "/tmp/mysql.sock" {
		t.Fatalf("unexpected socket form data: %+v", data)
	}

	cfg := data.connectConfig()
	if cfg.SocketPath != "/tmp/mysql.sock" {
		t.Errorf("connectConfig socket = %q", cfg.SocketPath)
	}
	if got := dbs.BuildDSN(cfg); !strings.Contains(got, "@unix(/tmp/mysql.sock)/") {
		t.Errorf("expected a unix DSN, got %s", got)
	}

	prof := data.profile()
	if !prof.SocketEnabled || prof.SocketPath != "/tmp/mysql.sock" {
		t.Errorf("unexpected profile: %+v", prof)
	}
	if got := data.target(); got != "root@/tmp/mysql.sock" {
		t.Errorf("target should name the socket, got %q", got)
	}

	// Unticking drops the socket from the config and the profile.
	setSocketFieldVisible(form, false, "")
	off := readConnectionForm(form)
	if off.SocketEnabled || off.connectConfig().SocketPath != "" || off.profile().SocketEnabled {
		t.Errorf("expected no socket when disabled, got %+v", off)
	}
	if got := dbs.BuildDSN(off.connectConfig()); !strings.Contains(got, "@tcp(127.0.0.1:3306)/") {
		t.Errorf("expected TCP DSN when disabled, got %s", got)
	}
}

func TestActiveDSN_UsesActiveSocketPath(t *testing.T) {
	defer CloseActiveTransport()
	User, Pass, Host, Port = "app", "pw", "db.example", "3306"
	defer func() { User, Pass, Host, Port = "", "", "", "" }()

	ActiveNetwork, ActiveTLSName, ActiveSocketPath = "tcp", "", "/var/run/mysqld/mysqld.sock"
	if got := activeDSN("shop", "parseTime=false"); got != "app:pw@unix(/var/run/mysqld/mysqld.sock)/shop?parseTime=false" {
		t.Errorf("unexpected socket DSN: %s", got)
	}

	// Through a tunnel the network stays the tunnel's; the socket is resolved on the bastion.
	ActiveNetwork = "pheri-ssh-2"
	if got := activeDSN("shop", ""); got != "app:pw@pheri-ssh-2(/var/run/mysqld/mysqld.sock)/shop" {
		t.Errorf("unexpected tunnelled socket DSN: %s", got)
	}

	CloseActiveTransport()
	if ActiveSocketPath != "" {
		t.Errorf("expected the socket path cleared on disconnect, got %q", ActiveSocketPath)
	}
	if got := activeDSN("shop", ""); got != "app:pw@tcp(db.example:3306)/shop" {
		t.Errorf("expected TCP after reset, got %s", got)
	}
}
