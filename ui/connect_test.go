// ui/connect_test.go
package ui

import (
	"errors"
	"strings"
	"testing"

	"mysql-tui/dbs"

	"github.com/rivo/tview"
)

func TestShowConnectionForm_Render(t *testing.T) {
	app := tview.NewApplication()

	// Invoke connection form without CLI args
	ShowConnectionForm(app, "", "", "", "")

	// Check defaults
	if ActiveEnv != "DEV" {
		t.Errorf("expected default ActiveEnv to be DEV, got %s", ActiveEnv)
	}
	if ActiveReadOnly != false {
		t.Errorf("expected default ActiveReadOnly to be false")
	}
}

func TestConnectionErrorPresentationFormatting(t *testing.T) {
	tests := []struct {
		name          string
		inputErr      error
		expectedTitle string
	}{
		{
			name:          "timeout error",
			inputErr:      errors.New("dial tcp 10.255.255.1:3306: i/o timeout"),
			expectedTitle: "Connection Timed Out",
		},
		{
			name:          "connection refused",
			inputErr:      errors.New("dial tcp 127.0.0.1:3306: connect: connection refused"),
			expectedTitle: "Connection Refused",
		},
		{
			name:          "auth failure",
			inputErr:      errors.New("Error 1045: Access denied for user 'tester'@'localhost'"),
			expectedTitle: "Authentication Failed",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			info := dbs.CategorizeConnectionError(tc.inputErr)
			if !strings.Contains(info.Title, tc.expectedTitle) {
				t.Errorf("expected title to contain %q, got %q", tc.expectedTitle, info.Title)
			}
			if info.Hint == "" {
				t.Errorf("expected non-empty hint for %s", tc.name)
			}
		})
	}
}

func TestShowConnectionForm_SplitPaneLayout(t *testing.T) {
	app := tview.NewApplication()
	ShowConnectionForm(app, "", "", "", "")

	if ActiveEnv != "DEV" {
		t.Errorf("expected ActiveEnv to be reset to DEV, got %s", ActiveEnv)
	}
	if ActiveReadOnly != false {
		t.Errorf("expected ActiveReadOnly to be reset to false")
	}

	// Verify focus is assigned to profile list on initial launch
	focus := app.GetFocus()
	if focus == nil {
		t.Fatalf("expected non-nil focus on initial split-pane render")
	}
}

func TestAttemptBackToLogin_UncommittedBarrier(t *testing.T) {
	defer ResetTransactionState()

	app := tview.NewApplication()
	ResetTransactionState()

	// Clean state (0 uncommitted mutations) should allow immediate logout
	User = "tester"
	Host = "127.0.0.1"
	if ok := attemptBackToLogin(app, nil); !ok {
		t.Errorf("expected attemptBackToLogin to proceed when uncommitted count is 0")
	}
	if User != "" || Host != "" {
		t.Errorf("expected credentials to be cleared on clean logout, got User=%q Host=%q", User, Host)
	}

	// Dirty state (>0 uncommitted mutations) should block immediate logout and show barrier modal
	SetAutoCommitMode(false)
	RecordMutationInTx("UPDATE orders SET status = 'shipped'", "SQL Editor")
	User = "tester"
	Host = "127.0.0.1"

	if ok := attemptBackToLogin(app, nil); ok {
		t.Errorf("expected attemptBackToLogin to be blocked when uncommitted mutations exist")
	}
	if User != "tester" || Host != "127.0.0.1" {
		t.Errorf("expected credentials NOT to be cleared while barrier modal is active")
	}
}

// findConnectionForm walks the login layout and returns the connection details form.
func findConnectionForm(t *testing.T, app *tview.Application) *tview.Form {
	t.Helper()
	ShowConnectionForm(app, "", "", "", "")
	if activeLoginForm == nil {
		t.Fatal("connection form was not created")
	}
	return activeLoginForm
}

func TestSSHToggle_AddsAndRemovesFields(t *testing.T) {
	app := tview.NewApplication()
	form := findConnectionForm(t, app)

	// Collapsed: fixed items 0-8 (TLS mode dropdown last) + the socket and SSH toggles.
	if n := form.GetFormItemCount(); n != formIdxTLSMode+3 {
		t.Fatalf("expected %d items with SSH hidden, got %d", formIdxTLSMode+3, n)
	}
	if lbl := form.GetFormItem(formIdxTLSMode).GetLabel(); lbl != tlsModeLabel {
		t.Fatalf("expected TLS mode at index %d, got %q", formIdxTLSMode, lbl)
	}
	if idx := form.GetFormItemIndex(socketToggleLabel); idx != formIdxTLSMode+1 {
		t.Fatalf("expected socket toggle right after TLS mode, got index %d", idx)
	}
	if idx := form.GetFormItemIndex(sshToggleLabel); idx != formIdxTLSMode+2 {
		t.Fatalf("expected SSH toggle after the socket toggle, got index %d", idx)
	}

	setSSHFieldsVisible(form, true, sshFormValues{Host: "bastion.example.com", User: "ec2-user"})
	if n := form.GetFormItemCount(); n != formIdxTLSMode+3+6 {
		t.Fatalf("expected %d items with SSH shown, got %d", formIdxTLSMode+9, n)
	}
	if got := formTextByLabel(form, sshPortLabel); got != "22" {
		t.Errorf("expected default SSH port 22, got %q", got)
	}

	setSSHFieldsVisible(form, false, sshFormValues{})
	if n := form.GetFormItemCount(); n != formIdxTLSMode+3 {
		t.Fatalf("expected SSH fields removed, got %d items", n)
	}
}

func TestTLSMode_ShowsCertFieldsAndKeepsSSH(t *testing.T) {
	app := tview.NewApplication()
	form := findConnectionForm(t, app)
	dd := form.GetFormItem(formIdxTLSMode).(*tview.DropDown)

	setSSHFieldsVisible(form, true, sshFormValues{Host: "bastion.example.com", User: "ec2-user"})

	// Simulates the user picking Verify-Full: tview fires the selected callback.
	dd.SetCurrentOption(tlsModeIndex(dbs.TLSVerifyFull))
	if !tlsFieldsVisible(form) {
		t.Fatal("expected certificate fields after choosing Verify-Full")
	}
	if !sshFieldsVisible(form) || formTextByLabel(form, sshHostLabel) != "bastion.example.com" {
		t.Fatal("expected SSH fields and values to survive showing TLS fields")
	}
	caIdx, toggleIdx := form.GetFormItemIndex(tlsCALabel), form.GetFormItemIndex(sshToggleLabel)
	if caIdx != formIdxTLSMode+1 || toggleIdx != formIdxTLSMode+5 {
		t.Fatalf("expected TLS fields before the SSH toggle, got CA=%d toggle=%d", caIdx, toggleIdx)
	}
	form.GetFormItem(caIdx).(*tview.InputField).SetText("~/certs/rds-ca.pem")

	// Disable hides the fields; switching back restores the typed path.
	dd.SetCurrentOption(tlsModeIndex(dbs.TLSDisable))
	if tlsFieldsVisible(form) {
		t.Fatal("expected certificate fields hidden for Disable")
	}
	dd.SetCurrentOption(tlsModeIndex(dbs.TLSVerifyCA))
	if got := formTextByLabel(form, tlsCALabel); got != "~/certs/rds-ca.pem" {
		t.Errorf("expected CA path to survive mode switch, got %q", got)
	}

	data := readConnectionForm(form)
	cfg := data.connectConfig()
	if cfg.TLS == nil || cfg.TLS.Mode != dbs.TLSVerifyCA || cfg.TLS.CAPath != "~/certs/rds-ca.pem" {
		t.Fatalf("unexpected TLS config: %+v", cfg.TLS)
	}
	if cfg.SSH == nil {
		t.Fatal("expected SSH config alongside TLS")
	}
	prof := data.profile()
	if prof.TLSMode != "Verify-CA" || prof.TLSCAPath != "~/certs/rds-ca.pem" {
		t.Errorf("unexpected profile TLS fields: %+v", prof)
	}

	dd.SetCurrentOption(tlsModeIndex(dbs.TLSDisable))
	if cfg := readConnectionForm(form).connectConfig(); cfg.TLS != nil {
		t.Errorf("expected no TLS config when disabled, got %+v", cfg.TLS)
	}
}

func TestReadConnectionForm_MapsSSHConfig(t *testing.T) {
	app := tview.NewApplication()
	form := findConnectionForm(t, app)

	form.GetFormItem(formIdxHost).(*tview.InputField).SetText("mydb.internal")
	form.GetFormItem(formIdxPort).(*tview.InputField).SetText("3307")
	form.GetFormItem(formIdxUser).(*tview.InputField).SetText("app")
	form.GetFormItem(formIdxPass).(*tview.InputField).SetText("dbpw")
	setSSHFieldsVisible(form, true, sshFormValues{
		Host: " bastion.example.com ", Port: "2222", User: "ec2-user",
		Pass: "sshpw", KeyPath: "~/.ssh/id_ed25519", KeyPassphrase: "phrase",
	})

	data := readConnectionForm(form)
	if !data.SSHEnabled {
		t.Fatal("expected SSH enabled")
	}
	cfg := data.connectConfig()
	if cfg.Host != "mydb.internal" || cfg.Port != "3307" || cfg.User != "app" || cfg.Pass != "dbpw" {
		t.Errorf("unexpected DB config: %+v", cfg)
	}
	if cfg.SSH == nil || !cfg.SSH.Enabled {
		t.Fatal("expected SSH config")
	}
	if cfg.SSH.Host != "bastion.example.com" || cfg.SSH.Port != "2222" || cfg.SSH.User != "ec2-user" ||
		cfg.SSH.Password != "sshpw" || cfg.SSH.KeyPath != "~/.ssh/id_ed25519" || cfg.SSH.KeyPassphrase != "phrase" {
		t.Errorf("unexpected SSH config: %+v", *cfg.SSH)
	}

	prof := data.profile()
	if !prof.SSHEnabled || prof.SSHHost != "bastion.example.com" || prof.SSHPass != "sshpw" {
		t.Errorf("unexpected profile: %+v", prof)
	}

	// Disabling SSH drops tunnel config.
	setSSHFieldsVisible(form, false, sshFormValues{})
	if cfg := readConnectionForm(form).connectConfig(); cfg.SSH != nil {
		t.Errorf("expected no SSH config when disabled, got %+v", cfg.SSH)
	}
}

func TestActiveDSN_UsesActiveNetwork(t *testing.T) {
	defer CloseActiveTransport()
	User, Pass, Host, Port = "app", "pw", "mydb.internal", "3306"
	defer func() { User, Pass, Host, Port = "", "", "", "" }()

	ActiveNetwork = "tcp"
	if got := activeDSN("shop", "parseTime=false"); got != "app:pw@tcp(mydb.internal:3306)/shop?parseTime=false" {
		t.Errorf("unexpected tcp DSN: %s", got)
	}
	ActiveNetwork = "pheri-ssh-7"
	if got := activeDSN("shop", ""); got != "app:pw@pheri-ssh-7(mydb.internal:3306)/shop" {
		t.Errorf("unexpected tunnel DSN: %s", got)
	}
	ActiveTLSName = "pheri-tls-3"
	if got := activeDSN("shop", "parseTime=false"); got != "app:pw@pheri-ssh-7(mydb.internal:3306)/shop?parseTime=false&tls=pheri-tls-3" {
		t.Errorf("unexpected TLS DSN: %s", got)
	}
	if got := activeDSN("shop", ""); got != "app:pw@pheri-ssh-7(mydb.internal:3306)/shop?tls=pheri-tls-3" {
		t.Errorf("unexpected TLS DSN without params: %s", got)
	}
}

func TestCloseActiveTransport_NilSafeAndResets(t *testing.T) {
	ActiveTransport = nil
	ActiveNetwork = "pheri-ssh-99"
	ActiveTLSName = "pheri-tls-99"
	CloseActiveTransport()
	if ActiveNetwork != "tcp" || ActiveTLSName != "" || ActiveTransport != nil {
		t.Errorf("expected reset to tcp/\"\"/nil, got %q/%q/%v", ActiveNetwork, ActiveTLSName, ActiveTransport)
	}
}

func TestSSHToggle_UserToggleKeepsTypedValues(t *testing.T) {
	app := tview.NewApplication()
	form := findConnectionForm(t, app)
	cb := sshToggle(form)

	// Simulates the user ticking the box: tview fires the changed callback from SetChecked.
	cb.SetChecked(true)
	if !sshFieldsVisible(form) {
		t.Fatal("expected SSH fields after ticking the checkbox")
	}
	form.GetFormItem(form.GetFormItemIndex(sshHostLabel)).(*tview.InputField).SetText("bastion.example.com")

	cb.SetChecked(false)
	if sshFieldsVisible(form) {
		t.Fatal("expected SSH fields hidden after unticking")
	}
	cb.SetChecked(true)
	if got := formTextByLabel(form, sshHostLabel); got != "bastion.example.com" {
		t.Errorf("expected typed SSH host to survive toggle, got %q", got)
	}
}

func TestConnectionForm_EngineSwitchDefaultsAndReadForm(t *testing.T) {
	app := tview.NewApplication()
	form := findConnectionForm(t, app)

	engineDD := form.GetFormItem(formIdxEngine).(*tview.DropDown)
	engineDD.SetCurrentOption(engineIndex(dbs.EnginePostgres))

	data := readConnectionForm(form)
	if data.Engine != dbs.EnginePostgres {
		t.Fatalf("expected PostgreSQL engine, got %v", data.Engine)
	}
	if data.Port != "5432" || data.User != "postgres" || data.Database != "postgres" {
		t.Errorf("expected postgres defaults (5432/postgres/postgres), got port=%q user=%q db=%q", data.Port, data.User, data.Database)
	}

	cfg := data.connectConfig()
	if cfg.Engine != dbs.EnginePostgres || cfg.Port != "5432" || cfg.Database != "postgres" {
		t.Errorf("unexpected connectConfig: %+v", cfg)
	}

	// Custom port should not be overwritten when switching back to MySQL
	form.GetFormItem(formIdxPort).(*tview.InputField).SetText("15432")
	engineDD.SetCurrentOption(engineIndex(dbs.EngineMySQL))
	back := readConnectionForm(form)
	if back.Engine != dbs.EngineMySQL || back.Port != "15432" || back.User != "root" || back.Database != "" {
		t.Errorf("expected MySQL switch keeping custom port 15432, got %+v", back)
	}
}
