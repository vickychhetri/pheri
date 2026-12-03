// ui/connect.go
package ui

import (
	"database/sql"
	"fmt"
	"log"
	"mysql-tui/dbs"
	"mysql-tui/phhistory"
	"net"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var user, pass, host, port string
var User, Pass, Host, Port string
var ActiveEnv string = "DEV"
var ActiveReadOnly bool = false
var ActiveEngine dbs.Engine = dbs.EngineMySQL
var ActiveDatabase string
var ActiveConnectConfig dbs.ConnectConfig

// ActiveNetwork is the MySQL driver network for the current session: "tcp", or the
// registered SSH tunnel network name when connected through a bastion (PHERI-20).
var ActiveNetwork string = "tcp"

// ActiveTLSName is the registered driver TLS config for the current session (PHERI-21),
// or "" when the connection is not encrypted.
var ActiveTLSName string

// ActiveSocketPath is the Unix socket backing the current session (PHERI-22), or "" for TCP.
var ActiveSocketPath string

// ActiveTransport holds the SSH tunnel / TLS registration backing the current session.
var ActiveTransport *dbs.ConnResources

// activeLoginForm is the connection details form currently shown on the login screen.
var activeLoginForm *tview.Form

// CloseActiveTransport tears down the session's SSH tunnel and TLS registration (if any)
// and resets to plain tcp. Call only after the session's *sql.DB pools have been closed.
func CloseActiveTransport() {
	if ActiveTransport != nil {
		_ = ActiveTransport.Close()
		ActiveTransport = nil
	}
	ActiveNetwork = "tcp"
	ActiveTLSName = ""
	ActiveSocketPath = ""
	ActiveEngine = dbs.EngineMySQL
	ActiveDatabase = ""
	ActiveConnectConfig = dbs.ConnectConfig{}
}

// openSessionPool opens a new *sql.DB pool targeting dbName using the active engine and transport.
func openSessionPool(dbName string) (*sql.DB, error) {
	cfg := ActiveConnectConfig
	if cfg.Engine == "" {
		cfg = dbs.DefaultConnectConfigForEngine(ActiveEngine, User, Pass, Host, Port)
	}
	cfg.Database = dbName
	if ActiveSocketPath != "" && cfg.SocketPath == "" {
		cfg.SocketPath = ActiveSocketPath
	}
	dbs.AttachTransport(&cfg, ActiveTransport)
	return dbs.OpenWithConfig(cfg)
}

// activeDSN builds a DSN for the current session credentials, routed over ActiveNetwork and
// ActiveTLSName so secondary pools (export/import) use the same tunnel and encryption.
func activeDSN(dbName, params string) string {
	network := ActiveNetwork
	if network == "" {
		network = "tcp"
	}
	addr := net.JoinHostPort(Host, Port)
	if ActiveSocketPath != "" {
		// An SSH tunnel keeps its own network name and resolves the path on the bastion.
		addr = ActiveSocketPath
		if network == "tcp" {
			network = "unix"
		}
	}
	dsn := fmt.Sprintf("%s:%s@%s(%s)/%s", User, Pass, network, addr, dbName)
	if ActiveTLSName != "" {
		if params != "" {
			params += "&"
		}
		params += "tls=" + ActiveTLSName
	}
	if params != "" {
		dsn += "?" + params
	}
	return dsn
}

// Connection form layout. Items 0-8 are fixed. Everything after the TLS mode dropdown is the
// dynamic tail rebuilt by layoutDynamicFields: [TLS file fields] + SSH toggle + [SSH fields].
// Dynamic items change position, so always look them up by label.
const (
	formIdxEngine = iota
	formIdxName
	formIdxHost
	formIdxPort
	formIdxUser
	formIdxPass
	formIdxDatabase
	formIdxEnv
	formIdxReadOnly
	formIdxRemember
	formIdxTLSMode
)

const (
	engineLabel           = "Database Engine"
	databaseLabel         = "Database"
	tlsModeLabel          = "SSL / TLS Mode"
	tlsCALabel            = "CA File"
	tlsCertLabel          = "Client Cert"
	tlsKeyLabel           = "Client Key"
	socketToggleLabel     = "Use Unix Socket (Local)"
	socketPathLabel       = "Socket Path"
	sshToggleLabel        = "Use SSH Tunnel (Bastion)"
	sshHostLabel          = "SSH Host"
	sshPortLabel          = "SSH Port"
	sshUserLabel          = "SSH User"
	sshPassLabel          = "SSH Password"
	sshKeyPathLabel       = "SSH Key File"
	sshKeyPassphraseLabel = "Key Passphrase"
)

// sshFormValues holds the SSH inputs so they survive the fields being hidden and shown again.
type sshFormValues struct {
	Host, Port, User, Pass, KeyPath, KeyPassphrase string
}

// tlsFormValues holds the certificate paths so they survive the fields being hidden.
type tlsFormValues struct {
	CAPath, CertPath, KeyPath string
}

// connectionFormData is a snapshot of every field on the connection form.
type connectionFormData struct {
	Engine                            dbs.Engine
	Name, Host, Port, User, Pass      string
	Database, Env                     string
	ReadOnly, Remember, SSHEnabled    bool
	SSH                               sshFormValues
	TLSMode                           dbs.TLSMode
	TLS                               tlsFormValues
	SocketEnabled                     bool
	SocketPath                        string
}

func engineOptions() []string {
	opts := make([]string, len(dbs.Engines))
	for i, e := range dbs.Engines {
		opts[i] = e.DisplayName()
	}
	return opts
}

func engineIndex(eng dbs.Engine) int {
	target := dbs.ParseEngine(string(eng))
	for i, e := range dbs.Engines {
		if e == target {
			return i
		}
	}
	return 0
}

func selectedEngine(form *tview.Form) dbs.Engine {
	if dd, ok := form.GetFormItem(formIdxEngine).(*tview.DropDown); ok {
		_, opt := dd.GetCurrentOption()
		return dbs.ParseEngine(opt)
	}
	return dbs.EngineMySQL
}

func tlsModeOptions() []string {
	opts := make([]string, len(dbs.TLSModes))
	for i, m := range dbs.TLSModes {
		opts[i] = string(m)
	}
	return opts
}

func tlsModeIndex(mode dbs.TLSMode) int {
	for i, m := range dbs.TLSModes {
		if m == mode {
			return i
		}
	}
	return 0
}

func sshFieldsVisible(form *tview.Form) bool {
	return form.GetFormItemIndex(sshHostLabel) >= 0
}

func tlsFieldsVisible(form *tview.Form) bool {
	return form.GetFormItemIndex(tlsCALabel) >= 0
}

func formText(form *tview.Form, idx int) string {
	if idx < 0 || idx >= form.GetFormItemCount() {
		return ""
	}
	if f, ok := form.GetFormItem(idx).(*tview.InputField); ok {
		return f.GetText()
	}
	return ""
}

func formTextByLabel(form *tview.Form, label string) string {
	return formText(form, form.GetFormItemIndex(label))
}

func readSSHValues(form *tview.Form) sshFormValues {
	return sshFormValues{
		Host:          formTextByLabel(form, sshHostLabel),
		Port:          formTextByLabel(form, sshPortLabel),
		User:          formTextByLabel(form, sshUserLabel),
		Pass:          formTextByLabel(form, sshPassLabel),
		KeyPath:       formTextByLabel(form, sshKeyPathLabel),
		KeyPassphrase: formTextByLabel(form, sshKeyPassphraseLabel),
	}
}

func readTLSValues(form *tview.Form) tlsFormValues {
	return tlsFormValues{
		CAPath:   formTextByLabel(form, tlsCALabel),
		CertPath: formTextByLabel(form, tlsCertLabel),
		KeyPath:  formTextByLabel(form, tlsKeyLabel),
	}
}

func selectedTLSMode(form *tview.Form) dbs.TLSMode {
	if dd, ok := form.GetFormItem(formIdxTLSMode).(*tview.DropDown); ok {
		_, opt := dd.GetCurrentOption()
		return dbs.ParseTLSMode(opt)
	}
	return dbs.TLSDisable
}

func formCheckbox(form *tview.Form, label string) *tview.Checkbox {
	idx := form.GetFormItemIndex(label)
	if idx < 0 {
		return nil
	}
	cb, _ := form.GetFormItem(idx).(*tview.Checkbox)
	return cb
}

func sshToggle(form *tview.Form) *tview.Checkbox { return formCheckbox(form, sshToggleLabel) }

func socketToggle(form *tview.Form) *tview.Checkbox { return formCheckbox(form, socketToggleLabel) }

func socketFieldVisible(form *tview.Form) bool {
	return form.GetFormItemIndex(socketPathLabel) >= 0
}

// syncingSSHToggle / syncingSocketToggle are true while layoutDynamicFields updates a checkbox
// programmatically. tview's Checkbox.SetChecked fires the changed callback, so the callback must
// ignore those calls to avoid infinite recursion and to keep it from overwriting cached values.
var syncingSSHToggle bool
var syncingSocketToggle bool
var syncingEngineToggle bool

// setCheckboxSilently syncs a toggle without letting its changed callback act on the update.
func setCheckboxSilently(cb *tview.Checkbox, checked bool, guard *bool) {
	if cb.IsChecked() == checked {
		return
	}
	*guard = true
	cb.SetChecked(checked)
	*guard = false
}

func pathField(label, text, placeholder string) *tview.InputField {
	return tview.NewInputField().
		SetLabel(label).
		SetText(text).
		SetFieldWidth(30).
		SetPlaceholder(placeholder)
}

// dynamicFormState is the state of the form's collapsible tail: the TLS certificate inputs,
// the Unix socket path, and the SSH gateway inputs, each with its visibility.
type dynamicFormState struct {
	TLSVisible    bool
	TLS           tlsFormValues
	SocketVisible bool
	SocketPath    string
	SSHVisible    bool
	SSH           sshFormValues
}

// readDynamicState snapshots the tail as it currently stands on the form.
func readDynamicState(form *tview.Form) dynamicFormState {
	return dynamicFormState{
		TLSVisible:    tlsFieldsVisible(form),
		TLS:           readTLSValues(form),
		SocketVisible: socketFieldVisible(form),
		SocketPath:    formTextByLabel(form, socketPathLabel),
		SSHVisible:    sshFieldsVisible(form),
		SSH:           readSSHValues(form),
	}
}

// layoutDynamicFields rebuilds the form after the TLS mode dropdown as
// [TLS fields] + socket toggle + [socket path] + SSH toggle + [SSH fields].
// The checkboxes are moved, not recreated, so their changed callbacks survive.
func layoutDynamicFields(form *tview.Form, s dynamicFormState) {
	socketCB := socketToggle(form)
	sshCB := sshToggle(form)

	for form.GetFormItemCount() > formIdxTLSMode+1 {
		form.RemoveFormItem(formIdxTLSMode + 1)
	}

	if s.TLSVisible {
		form.
			AddFormItem(pathField(tlsCALabel, s.TLS.CAPath, "~/certs/ca.pem (blank = system CAs)")).
			AddFormItem(pathField(tlsCertLabel, s.TLS.CertPath, "optional, for mutual TLS")).
			AddFormItem(pathField(tlsKeyLabel, s.TLS.KeyPath, "optional, unencrypted PEM key"))
	}

	if socketCB != nil {
		setCheckboxSilently(socketCB, s.SocketVisible, &syncingSocketToggle)
		form.AddFormItem(socketCB)
		if s.SocketVisible {
			form.AddFormItem(pathField(socketPathLabel, s.SocketPath, dbs.CommonSocketPaths[0]))
		}
	}

	if sshCB == nil {
		return
	}
	setCheckboxSilently(sshCB, s.SSHVisible, &syncingSSHToggle)
	form.AddFormItem(sshCB)
	if !s.SSHVisible {
		return
	}
	if s.SSH.Port == "" {
		s.SSH.Port = dbs.DefaultSSHPort
	}
	form.
		AddInputField(sshHostLabel, s.SSH.Host, 30, nil, nil).
		AddInputField(sshPortLabel, s.SSH.Port, 8, nil, nil).
		AddInputField(sshUserLabel, s.SSH.User, 30, nil, nil).
		AddPasswordField(sshPassLabel, s.SSH.Pass, 30, '*', nil).
		AddFormItem(pathField(sshKeyPathLabel, s.SSH.KeyPath, "~/.ssh/id_ed25519")).
		AddPasswordField(sshKeyPassphraseLabel, s.SSH.KeyPassphrase, 30, '*', nil)
}

// setSSHFieldsVisible shows or hides the SSH inputs, leaving the other groups as they are.
func setSSHFieldsVisible(form *tview.Form, visible bool, vals sshFormValues) {
	s := readDynamicState(form)
	s.SSHVisible, s.SSH = visible, vals
	layoutDynamicFields(form, s)
}

// setTLSFieldsVisible shows or hides the certificate inputs, leaving the other groups as they are.
func setTLSFieldsVisible(form *tview.Form, visible bool, vals tlsFormValues) {
	s := readDynamicState(form)
	s.TLSVisible, s.TLS = visible, vals
	layoutDynamicFields(form, s)
}

// setSocketFieldVisible shows or hides the socket path input, leaving the other groups as they are.
func setSocketFieldVisible(form *tview.Form, visible bool, path string) {
	s := readDynamicState(form)
	s.SocketVisible, s.SocketPath = visible, path
	layoutDynamicFields(form, s)
}

func readConnectionForm(form *tview.Form) connectionFormData {
	d := connectionFormData{
		Engine:   selectedEngine(form),
		Name:     formText(form, formIdxName),
		Host:     formText(form, formIdxHost),
		Port:     formText(form, formIdxPort),
		User:     formText(form, formIdxUser),
		Pass:     formText(form, formIdxPass),
		Database: strings.TrimSpace(formText(form, formIdxDatabase)),
		Env:      "DEV",
	}
	_, envOpt := form.GetFormItem(formIdxEnv).(*tview.DropDown).GetCurrentOption()
	if strings.Contains(envOpt, "PROD") {
		d.Env = "PROD"
	} else if strings.Contains(envOpt, "STAGING") {
		d.Env = "STAGING"
	}
	d.ReadOnly = form.GetFormItem(formIdxReadOnly).(*tview.Checkbox).IsChecked()
	d.Remember = form.GetFormItem(formIdxRemember).(*tview.Checkbox).IsChecked()
	d.TLSMode = selectedTLSMode(form)
	if d.TLSMode != dbs.TLSDisable {
		d.TLS = readTLSValues(form)
	}
	if cb := socketToggle(form); cb != nil {
		d.SocketEnabled = cb.IsChecked()
	}
	if d.SocketEnabled {
		d.SocketPath = strings.TrimSpace(formTextByLabel(form, socketPathLabel))
	}
	if cb := sshToggle(form); cb != nil {
		d.SSHEnabled = cb.IsChecked()
	}
	if d.SSHEnabled {
		d.SSH = readSSHValues(form)
	}
	return d
}

// connectConfig converts the form snapshot into a dbs.ConnectConfig (with SSH if enabled).
func (d connectionFormData) connectConfig() dbs.ConnectConfig {
	cfg := dbs.DefaultConnectConfigForEngine(d.Engine, d.User, d.Pass, d.Host, d.Port)
	if strings.TrimSpace(d.Database) != "" {
		cfg.Database = strings.TrimSpace(d.Database)
	}
	if d.SSHEnabled {
		cfg.SSH = &dbs.SSHConfig{
			Enabled:       true,
			Host:          strings.TrimSpace(d.SSH.Host),
			Port:          strings.TrimSpace(d.SSH.Port),
			User:          strings.TrimSpace(d.SSH.User),
			Password:      d.SSH.Pass,
			KeyPath:       strings.TrimSpace(d.SSH.KeyPath),
			KeyPassphrase: d.SSH.KeyPassphrase,
		}
	}
	if d.TLSMode != dbs.TLSDisable {
		cfg.TLS = &dbs.TLSConfig{
			Mode:     d.TLSMode,
			CAPath:   strings.TrimSpace(d.TLS.CAPath),
			CertPath: strings.TrimSpace(d.TLS.CertPath),
			KeyPath:  strings.TrimSpace(d.TLS.KeyPath),
		}
	}
	if d.SocketEnabled {
		cfg.SocketPath = strings.TrimSpace(d.SocketPath)
	}
	return cfg
}

// profile converts the form snapshot into a savable connection profile.
func (d connectionFormData) profile() phhistory.ConnectionProfile {
	p := phhistory.ConnectionProfile{
		Name:        d.Name,
		Engine:      string(dbs.ParseEngine(string(d.Engine))),
		Host:        d.Host,
		Port:        d.Port,
		User:        d.User,
		Pass:        d.Pass,
		Database:    strings.TrimSpace(d.Database),
		Environment: d.Env,
		ReadOnly:    d.ReadOnly,
		SSHEnabled:  d.SSHEnabled,
	}
	if d.SSHEnabled {
		p.SSHHost = strings.TrimSpace(d.SSH.Host)
		p.SSHPort = strings.TrimSpace(d.SSH.Port)
		p.SSHUser = strings.TrimSpace(d.SSH.User)
		p.SSHPass = d.SSH.Pass
		p.SSHKeyPath = strings.TrimSpace(d.SSH.KeyPath)
		p.SSHKeyPassphrase = d.SSH.KeyPassphrase
	}
	if d.TLSMode != dbs.TLSDisable {
		p.TLSMode = string(d.TLSMode)
		p.TLSCAPath = strings.TrimSpace(d.TLS.CAPath)
		p.TLSCertPath = strings.TrimSpace(d.TLS.CertPath)
		p.TLSKeyPath = strings.TrimSpace(d.TLS.KeyPath)
	}
	p.SocketEnabled = d.SocketEnabled
	if d.SocketEnabled {
		p.SocketPath = strings.TrimSpace(d.SocketPath)
	}
	return p
}

// target describes where the connection goes, for status messages.
func (d connectionFormData) target() string {
	t := fmt.Sprintf("%s@%s:%s", d.User, d.Host, d.Port)
	if d.SocketEnabled && strings.TrimSpace(d.SocketPath) != "" {
		t = fmt.Sprintf("%s@%s", d.User, strings.TrimSpace(d.SocketPath))
	}
	if d.SSHEnabled {
		t += fmt.Sprintf(" via SSH %s@%s", strings.TrimSpace(d.SSH.User), strings.TrimSpace(d.SSH.Host))
	}
	if d.TLSMode != dbs.TLSDisable {
		t += fmt.Sprintf(" (SSL/TLS %s)", d.TLSMode)
	}
	return t
}

func ShowConnectionForm(app *tview.Application, userArg, passArg, hostArg, portArg string) {
	ShowConnectionFormWithEngine(app, dbs.EngineMySQL, userArg, passArg, hostArg, portArg, "")
}

// ShowConnectionFormWithEngine launches the login screen or connects immediately when CLI args are given.
func ShowConnectionFormWithEngine(app *tview.Application, engineArg dbs.Engine, userArg, passArg, hostArg, portArg, dbArg string) {
	// Returning to the login screen ends any tunnelled session.
	CloseActiveTransport()
	ActiveScreen = "login"
	ActiveLoginDB = nil
	ActiveEnv = "DEV"
	ActiveReadOnly = false

	if userArg != "" && hostArg != "" && portArg != "" {
		eng := dbs.ParseEngine(string(engineArg))
		cfg := dbs.DefaultConnectConfigForEngine(eng, userArg, passArg, hostArg, portArg)
		if strings.TrimSpace(dbArg) != "" {
			cfg.Database = strings.TrimSpace(dbArg)
		}
		ActiveEngine = eng
		ActiveDatabase = cfg.Database
		ActiveConnectConfig = cfg
		User = userArg
		Pass = passArg
		Host = hostArg
		Port = cfg.Port
		conn, err := dbs.ConnectWithConfig(cfg)
		if err != nil {
			errInfo := dbs.CategorizeConnectionError(err)
			log.Printf("Connection error (%s): %s - %s", errInfo.Category, errInfo.Title, errInfo.Message)
			if errInfo.Hint != "" {
				log.Printf("Remediation: %s", errInfo.Hint)
			}
			app.Stop()
			return
		}
		ShowDatabaseList(app, conn)
		return
	}

	// 1. Top Brand Header Bar
	header := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter)
	header.SetText(FormatThemeMarkup(" [white::b]PHERI DATABASE MANAGER[-::-]  [gray]v4.0.0[-]  [gray]│[-]  [aqua::b]Terminal MySQL & PostgreSQL Client[-::-]"))
	header.SetBackgroundColor(CurrentTheme.HeaderBg)

	// 2. Left Panel: Saved Connection Profiles List
	profileList := tview.NewList().ShowSecondaryText(true)
	StyleBox(profileList.Box, "Saved Connection Profiles", true)
	profileList.SetBackgroundColor(CurrentTheme.SurfaceBg)
	StyleList(profileList)

	// 3. Right Panel: Connection Details Form
	form := tview.NewForm()
	StyleBox(form.Box, "Connection Details & Authentication", false)
	form.SetBorderPadding(0, 0, 2, 2)
	form.SetBackgroundColor(CurrentTheme.SurfaceBg)
	form.SetFieldBackgroundColor(CurrentTheme.FieldBg)
	form.SetFieldTextColor(CurrentTheme.TextPrimary)
	form.SetLabelColor(CurrentTheme.AccentPrimary)
	form.SetButtonBackgroundColor(CurrentTheme.SelectedBg)
	form.SetButtonTextColor(CurrentTheme.SelectedFg)

	var onEngineChanged func(eng dbs.Engine) // set once the status line exists
	form.
		AddDropDown(engineLabel, engineOptions(), 0, func(option string, _ int) {
			if syncingEngineToggle || form.GetFormItemCount() <= formIdxDatabase {
				return
			}
			eng := dbs.ParseEngine(option)
			if portField, ok := form.GetFormItem(formIdxPort).(*tview.InputField); ok {
				curPort := strings.TrimSpace(portField.GetText())
				if curPort == "" || curPort == dbs.DefaultPort || curPort == dbs.DefaultPostgresPort {
					portField.SetText(eng.DefaultPort())
				}
			}
			if userField, ok := form.GetFormItem(formIdxUser).(*tview.InputField); ok {
				curUser := strings.TrimSpace(userField.GetText())
				if curUser == "" || curUser == "root" || curUser == "postgres" {
					userField.SetText(eng.DefaultUser())
				}
			}
			if dbField, ok := form.GetFormItem(formIdxDatabase).(*tview.InputField); ok {
				curDB := strings.TrimSpace(dbField.GetText())
				if eng == dbs.EnginePostgres && curDB == "" {
					dbField.SetText(dbs.EnginePostgres.DefaultDatabase())
				} else if eng == dbs.EngineMySQL && curDB == dbs.EnginePostgres.DefaultDatabase() {
					dbField.SetText("")
				}
			}
			if onEngineChanged != nil {
				onEngineChanged(eng)
			}
		}).
		AddInputField("Profile Name", "", 30, nil, nil).
		AddInputField("Host / IP", "127.0.0.1", 30, nil, nil).
		AddInputField("Port", "3306", 8, nil, nil).
		AddInputField("User", "root", 30, nil, nil).
		AddPasswordField("Password", "", 30, '*', nil).
		AddInputField(databaseLabel, "", 30, nil, nil).
		AddDropDown("Environment Tag", []string{"DEV (Development)", "STAGING (Test/Staging)", "PROD (Production)"}, 0, nil).
		AddCheckbox("Read-Only Mode (Block Write Queries)", false, nil).
		AddCheckbox("Save Credentials (AES-256-GCM)", true, nil)
	// TLS paths are cached so switching to Disable and back doesn't lose them.
	var tlsCache tlsFormValues
	var onTLSModeChanged func(mode dbs.TLSMode) // set once the status line exists
	form.AddDropDown(tlsModeLabel, tlsModeOptions(), 0, func(option string, _ int) {
		if form.GetFormItemCount() <= formIdxTLSMode {
			return // fired while the dropdown is being constructed
		}
		mode := dbs.ParseTLSMode(option)
		visible := mode != dbs.TLSDisable
		if tlsFieldsVisible(form) {
			tlsCache = readTLSValues(form)
		}
		if visible != tlsFieldsVisible(form) {
			setTLSFieldsVisible(form, visible, tlsCache)
		}
		if onTLSModeChanged != nil {
			onTLSModeChanged(mode)
		}
	})
	// The socket path is cached so unticking and re-ticking the toggle doesn't lose it.
	var socketCache string
	var onSocketToggled func(checked bool) // set once the status line exists
	form.AddCheckbox(socketToggleLabel, false, func(checked bool) {
		if syncingSocketToggle {
			return // programmatic update from setSocketFieldVisible
		}
		if !checked && socketFieldVisible(form) {
			socketCache = formTextByLabel(form, socketPathLabel)
		}
		setSocketFieldVisible(form, checked, socketCache)
		if onSocketToggled != nil {
			onSocketToggled(checked)
		}
	})
	// SSH values are cached here so unticking and re-ticking the toggle doesn't lose them.
	var sshCache sshFormValues
	var onSSHToggled func(checked bool) // set once the status line exists
	form.AddCheckbox(sshToggleLabel, false, func(checked bool) {
		if syncingSSHToggle {
			return // programmatic update from setSSHFieldsVisible
		}
		if !checked && sshFieldsVisible(form) {
			sshCache = readSSHValues(form)
		}
		setSSHFieldsVisible(form, checked, sshCache)
		if onSSHToggled != nil {
			onSSHToggled(checked)
		}
	})

	activeLoginForm = form

	// 4. Live Feedback / Test Status Box
	testStatusView := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter)
	testStatusView.SetBackgroundColor(CurrentTheme.HeaderBg)
	testStatusView.SetText(FormatThemeMarkup(" [gray]Ready. Select a profile or enter connection credentials.[-]"))

	onEngineChanged = func(eng dbs.Engine) {
		if eng == dbs.EnginePostgres {
			testStatusView.SetText(FormatThemeMarkup(" [aqua::b]PostgreSQL selected:[-::-] [white]Default port 5432, initial database 'postgres' (supports SSL, SSH & Unix socket).[-]"))
		} else {
			testStatusView.SetText(FormatThemeMarkup(" [aqua::b]MySQL selected:[-::-] [white]Default port 3306 (Database field is optional).[-]"))
		}
	}

	onSSHToggled = func(checked bool) {
		if checked {
			testStatusView.SetText(FormatThemeMarkup(" [aqua::b]SSH Tunnel ON:[-::-] [white]Host/Port above = the database. Fill the gateway (bastion) login below. Press [yellow]F1[white] for a step-by-step guide.[-]"))
		} else {
			testStatusView.SetText(FormatThemeMarkup(" [gray]SSH Tunnel OFF: connecting to the database directly.[-]"))
		}
	}

	onTLSModeChanged = func(mode dbs.TLSMode) {
		hints := map[dbs.TLSMode]string{
			dbs.TLSDisable:    " [gray]SSL / TLS OFF: traffic to the database is not encrypted.[-]",
			dbs.TLSRequire:    " [aqua::b]Require:[-::-] [white]encrypted, but the server's certificate is not checked. CA File is ignored. Press [yellow]F1[white] for a guide.[-]",
			dbs.TLSVerifyCA:   " [aqua::b]Verify-CA:[-::-] [white]encrypted, and the certificate must be signed by your CA File (name not checked). Press [yellow]F1[white] for a guide.[-]",
			dbs.TLSVerifyFull: " [aqua::b]Verify-Full:[-::-] [white]encrypted, certificate signed by your CA File AND issued for Host / IP. Press [yellow]F1[white] for a guide.[-]",
		}
		testStatusView.SetText(FormatThemeMarkup(hints[mode]))
	}

	onSocketToggled = func(checked bool) {
		if checked {
			testStatusView.SetText(FormatThemeMarkup(" [aqua::b]Unix Socket ON:[-::-] [white]Host/Port above are ignored. Enter the server's socket file path below. Press [yellow]F1[white] for a guide.[-]"))
		} else {
			testStatusView.SetText(FormatThemeMarkup(" [gray]Unix Socket OFF: connecting over TCP using Host / IP and Port.[-]"))
		}
	}

	var profiles []phhistory.ConnectionProfile
	var mainLayout *tview.Flex
	var connectAction func()
	var testConnectionAction func()
	var reloadProfiles func(targetName string)

	populateFormWithProfile := func(p phhistory.ConnectionProfile) {
		eng := dbs.ParseEngine(p.Engine)
		syncingEngineToggle = true
		form.GetFormItem(formIdxEngine).(*tview.DropDown).SetCurrentOption(engineIndex(eng))
		syncingEngineToggle = false

		form.GetFormItem(formIdxName).(*tview.InputField).SetText(p.Name)
		form.GetFormItem(formIdxHost).(*tview.InputField).SetText(p.Host)
		portVal := p.Port
		if strings.TrimSpace(portVal) == "" {
			portVal = eng.DefaultPort()
		}
		form.GetFormItem(formIdxPort).(*tview.InputField).SetText(portVal)
		form.GetFormItem(formIdxUser).(*tview.InputField).SetText(p.User)
		form.GetFormItem(formIdxPass).(*tview.InputField).SetText(p.Pass)
		dbVal := p.Database
		if eng == dbs.EnginePostgres && strings.TrimSpace(dbVal) == "" {
			dbVal = eng.DefaultDatabase()
		}
		form.GetFormItem(formIdxDatabase).(*tview.InputField).SetText(dbVal)

		envIdx := 0
		if p.Environment == "STAGING" {
			envIdx = 1
		} else if p.Environment == "PROD" {
			envIdx = 2
		}
		form.GetFormItem(formIdxEnv).(*tview.DropDown).SetCurrentOption(envIdx)
		form.GetFormItem(formIdxReadOnly).(*tview.Checkbox).SetChecked(p.ReadOnly)
		mode := dbs.ParseTLSMode(p.TLSMode)
		form.GetFormItem(formIdxTLSMode).(*tview.DropDown).SetCurrentOption(tlsModeIndex(mode))
		tlsCache = tlsFormValues{CAPath: p.TLSCAPath, CertPath: p.TLSCertPath, KeyPath: p.TLSKeyPath}
		sshCache = sshFormValues{
			Host: p.SSHHost, Port: p.SSHPort, User: p.SSHUser,
			Pass: p.SSHPass, KeyPath: p.SSHKeyPath, KeyPassphrase: p.SSHKeyPassphrase,
		}
		socketCache = p.SocketPath
		layoutDynamicFields(form, dynamicFormState{
			TLSVisible:    mode != dbs.TLSDisable,
			TLS:           tlsCache,
			SocketVisible: p.SocketEnabled,
			SocketPath:    socketCache,
			SSHVisible:    p.SSHEnabled,
			SSH:           sshCache,
		})
		testStatusView.SetText(FormatThemeMarkup(fmt.Sprintf(" [gray]Loaded %s profile '%s'. Press [aqua]Connect[gray] or [yellow]Test Connection[gray].[-]", eng.DisplayName(), p.Name)))
	}

	clearForm := func() {
		syncingEngineToggle = true
		form.GetFormItem(formIdxEngine).(*tview.DropDown).SetCurrentOption(0)
		syncingEngineToggle = false
		form.GetFormItem(formIdxName).(*tview.InputField).SetText("")
		form.GetFormItem(formIdxHost).(*tview.InputField).SetText("127.0.0.1")
		form.GetFormItem(formIdxPort).(*tview.InputField).SetText("3306")
		form.GetFormItem(formIdxUser).(*tview.InputField).SetText("root")
		form.GetFormItem(formIdxPass).(*tview.InputField).SetText("")
		form.GetFormItem(formIdxDatabase).(*tview.InputField).SetText("")
		form.GetFormItem(formIdxEnv).(*tview.DropDown).SetCurrentOption(0)
		form.GetFormItem(formIdxReadOnly).(*tview.Checkbox).SetChecked(false)
		form.GetFormItem(formIdxTLSMode).(*tview.DropDown).SetCurrentOption(0)
		tlsCache = tlsFormValues{}
		sshCache = sshFormValues{}
		socketCache = ""
		layoutDynamicFields(form, dynamicFormState{})
		testStatusView.SetText(FormatThemeMarkup(" [gray]Configuring new connection. Enter credentials and connect.[-]"))
	}

	reloadProfiles = func(targetName string) {
		profileList.Clear()
		var err error
		profiles, err = phhistory.LoadSavedConnections()
		if err != nil {
			profiles = []phhistory.ConnectionProfile{}
		}

		profileList.AddItem("  + [ New Connection ]", "    Configure clean credentials", 'n', func() {
			clearForm()
			app.SetFocus(form)
		})

		selectedIdx := 0
		for idx, p := range profiles {
			pCopy := p
			envBadge := fmt.Sprintf("[green::b]%s[-::-]", tview.Escape("[DEV]"))
			if pCopy.Environment == "STAGING" {
				envBadge = fmt.Sprintf("[yellow::b]%s[-::-]", tview.Escape("[STAGE]"))
			} else if pCopy.Environment == "PROD" {
				envBadge = fmt.Sprintf("[red::b]%s[-::-]", tview.Escape("[PROD]"))
			}

			eng := dbs.ParseEngine(pCopy.Engine)
			engBadge := fmt.Sprintf("[aqua::b]%s[-::-]", tview.Escape("["+eng.Badge()+"]"))
			if eng == dbs.EnginePostgres {
				engBadge = fmt.Sprintf("[purple::b]%s[-::-]", tview.Escape("["+eng.Badge()+"]"))
			}

			displayName := pCopy.Name
			subText := fmt.Sprintf("    %s@%s:%s", pCopy.User, pCopy.Host, pCopy.Port)
			if displayName == "" {
				displayName = fmt.Sprintf("%s@%s:%s", pCopy.User, pCopy.Host, pCopy.Port)
				subText = fmt.Sprintf("    Port: %s │ User: %s", pCopy.Port, pCopy.User)
			} else if displayName == fmt.Sprintf("%s@%s:%s", pCopy.User, pCopy.Host, pCopy.Port) || displayName == pCopy.ID {
				subText = fmt.Sprintf("    Port: %s │ User: %s", pCopy.Port, pCopy.User)
			}
			if pCopy.Database != "" {
				subText += " │ DB: " + pCopy.Database
			}
			if pCopy.SSHEnabled {
				subText += fmt.Sprintf(" │ ⇄ via %s@%s", pCopy.SSHUser, pCopy.SSHHost)
			}

			mainText := fmt.Sprintf("  %s %s %s", envBadge, engBadge, displayName)

			profileList.AddItem(mainText, subText, 0, func() {
				populateFormWithProfile(pCopy)
				connectAction()
			})

			if targetName != "" && (pCopy.Name == targetName || pCopy.ID == targetName) {
				selectedIdx = idx + 1
			}
		}

		if selectedIdx > 0 && selectedIdx < profileList.GetItemCount() {
			profileList.SetCurrentItem(selectedIdx)
		}
	}

	profileList.SetChangedFunc(func(index int, mainText, secondaryText string, shortcut rune) {
		if index == 0 {
			clearForm()
		} else if index-1 < len(profiles) {
			populateFormWithProfile(profiles[index-1])
		}
	})

	connectAction = func() {
		data := readConnectionForm(form)
		host, port, user, pass = data.Host, data.Port, data.User, data.Pass

		ActiveEnv = data.Env
		ActiveReadOnly = data.ReadOnly

		User = user
		Pass = pass
		Host = host
		Port = port

		phhistory.SetUser(user)
		phhistory.SetHost(host)
		phhistory.SetPort(port)

		if data.SSHEnabled {
			testStatusView.SetText(FormatThemeMarkup(fmt.Sprintf(" [yellow::b]Opening SSH tunnel and connecting to %s...[-::-]", tview.Escape(data.target()))))
		} else {
			testStatusView.SetText(FormatThemeMarkup(fmt.Sprintf(" [yellow::b]Connecting to %s...[-::-]", tview.Escape(data.target()))))
		}

		cfg := data.connectConfig()
		go func() {
			conn, transport, err := dbs.ConnectWithTunnel(cfg)
			if app == nil {
				// No UI to hand the session to; release resources.
				if conn != nil {
					_ = conn.Close()
				}
				_ = transport.Close()
				return
			}
			app.QueueUpdateDraw(func() {
				if err != nil {
					errInfo := dbs.CategorizeConnectionError(err)
					errBody := fmt.Sprintf("[red::b]Connection Failed: %s[::-]\n\n[white]%s\n\n[yellow]Suggestion:[::-] %s",
						errInfo.Title,
						errInfo.Message,
						errInfo.Hint,
					)
					if errInfo.RawErr != nil {
						errBody += fmt.Sprintf("\n\n[gray::d]Details: %s[::-]", errInfo.RawErr.Error())
					}
					testStatusView.SetText(FormatThemeMarkup(fmt.Sprintf(" [red::b]Connection Failed: %s[::-] [white]%s[-]", errInfo.Title, errInfo.Message)))

					modal := tview.NewModal().
						SetText(errBody).
						AddButtons([]string{"Try Again"}).
						SetBackgroundColor(tcell.ColorDarkBlue).
						SetButtonBackgroundColor(tcell.ColorDarkCyan).
						SetDoneFunc(func(buttonIndex int, buttonLabel string) {
							if mainLayout != nil {
								app.SetRoot(mainLayout, true).SetFocus(form)
							} else {
								app.SetRoot(form, true)
							}
						})
					app.SetRoot(modal, true)
					return
				}

				if data.Remember {
					_ = phhistory.SaveProfile(data.profile())
				}

				CloseActiveTransport()
				ActiveTransport = transport
				if transport.Tunnel != nil {
					ActiveNetwork = transport.Tunnel.Network()
				}
				ActiveTLSName = transport.TLS.Name()
				ActiveSocketPath = dbs.NormalizeSocketPath(cfg.SocketPath)
				ActiveEngine = dbs.ParseEngine(string(cfg.Engine))
				ActiveDatabase = cfg.Database
				dbs.AttachTransport(&cfg, transport)
				ActiveConnectConfig = cfg

				ShowDatabaseList(app, conn)
			})
		}()
	}

	testConnectionAction = func() {
		data := readConnectionForm(form)
		testStatusView.SetText(fmt.Sprintf(" [yellow::b]Testing connection to %s...[-::-]", tview.Escape(data.target())))

		cfg := data.connectConfig()
		go func() {
			latency, version, err := dbs.TestConnectionWithConfig(cfg)
			if app != nil {
				app.QueueUpdateDraw(func() {
					if err != nil {
						errInfo := dbs.CategorizeConnectionError(err)
						hintStr := ""
						if errInfo.Hint != "" {
							hintStr = fmt.Sprintf(" (Hint: %s)", errInfo.Hint)
						}
						testStatusView.SetText(FormatThemeMarkup(fmt.Sprintf(" [red::b]Connection Failed: %s[::-] [white]%s%s[-]", errInfo.Title, errInfo.Message, hintStr)))
					} else {
						verStr := ""
						if version != "" {
							if strings.HasPrefix(strings.ToLower(version), "postgresql") {
								verStr = " │ " + version
							} else {
								verStr = fmt.Sprintf(" │ %s %s", data.Engine.DisplayName(), version)
							}
						}
						testStatusView.SetText(FormatThemeMarkup(fmt.Sprintf(" [lime::b]Connection Successful![-::-] [white]Latency: %dms%s[-]", latency.Milliseconds(), verStr)))
					}
				})
			}
		}()
	}

	saveProfileAction := func() {
		data := readConnectionForm(form)
		prof := data.profile()
		if err := phhistory.SaveProfile(prof); err != nil {
			testStatusView.SetText(fmt.Sprintf(" [red::b]Error saving profile: %v[-::-]", err))
		} else {
			testStatusView.SetText(" [lime::b]Profile saved successfully![-::-]")
			target := data.Name
			if strings.TrimSpace(target) == "" {
				target = phhistory.ProfileID(prof)
			}
			reloadProfiles(target)
		}
	}

	deleteProfileAction := func() {
		cur := profileList.GetCurrentItem()
		if cur > 0 && cur-1 < len(profiles) {
			target := profiles[cur-1]
			_ = phhistory.DeleteConnectionProfile(target.ID)
			testStatusView.SetText(fmt.Sprintf(" [yellow::b]Deleted profile '%s'[-::-]", target.Name))
			reloadProfiles("")
		} else {
			testStatusView.SetText(" [gray]Select a saved profile from the left list to delete.[-]")
		}
	}

	form.
		AddButton(" Connect ", connectAction).
		AddButton(" Test Ping ", testConnectionAction).
		AddButton(" Save Profile ", saveProfileAction).
		AddButton(" Theme (F12) ", func() { showThemePickerModal(app) }).
		AddButton(" Delete ", deleteProfileAction).
		AddButton(" Clear ", clearForm).
		AddButton(" Quit ", func() {
			app.Stop()
		})

	profileList.SetFocusFunc(func() {
		StyleBox(profileList.Box, "Saved Connection Profiles", true)
		StyleBox(form.Box, "Connection Details & Authentication", false)
	})
	form.SetFocusFunc(func() {
		StyleBox(profileList.Box, "Saved Connection Profiles", false)
		StyleBox(form.Box, "Connection Details & Authentication", true)
	})

	profileList.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyTab, tcell.KeyRight:
			app.SetFocus(form)
			return nil
		case tcell.KeyRune:
			if event.Rune() == 'n' || event.Rune() == 'N' {
				profileList.SetCurrentItem(0)
				app.SetFocus(form)
				return nil
			}
			if event.Rune() == 'd' || event.Rune() == 'D' {
				deleteProfileAction()
				return nil
			}
			if event.Rune() == 't' || event.Rune() == 'T' {
				testConnectionAction()
				return nil
			}
		}
		return event
	})

	form.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyBacktab {
			app.SetFocus(profileList)
			return nil
		}
		return event
	})

	reloadProfiles("")

	// 5. Status Footer
	footer := tview.NewTextView().
		SetText(FormatThemeMarkup(" [white::b]PHERI[-::-] [gray]│[-] [aqua::b]Tab / Shift+Tab[-::-] Switch Panels  [gray]│[-] [aqua::b]↑/↓[-::-] Select Profile  [gray]│[-] [aqua::b]Enter[-::-] Connect  [gray]│[-] [aqua::b]t[-::-] Test Ping  [gray]│[-] [aqua::b]n[-::-] New  [gray]│[-] [aqua::b]F12[-::-] Theme  [gray]│[-] [aqua::b]F1[-::-] Help  [gray]│[-] [aqua::b]Esc[-::-] Quit")).
		SetTextAlign(tview.AlignCenter).
		SetDynamicColors(true).
		SetBackgroundColor(CurrentTheme.HeaderBg)

	rightFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(form, 0, 1, true).
		AddItem(testStatusView, 1, 0, false)

	splitFlex := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(profileList, 38, 0, true).
		AddItem(rightFlex, 0, 1, false)

	mainLayout = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(header, 1, 0, false).
		AddItem(splitFlex, 0, 1, true).
		AddItem(footer, 1, 0, false)

	mainLayout.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyF1 {
			// Return to this login screen (keeping typed values and focus) when help closes.
			prevFocus := app.GetFocus()
			showHelpGuide(app, func() {
				app.SetRoot(mainLayout, true)
				if prevFocus != nil {
					app.SetFocus(prevFocus)
				}
			})
			return nil
		}
		if event.Key() == tcell.KeyF12 {
			showThemePickerModal(app)
			return nil
		}
		return event
	})

	app.SetRoot(mainLayout, true).SetFocus(profileList)
}

// attemptBackToLogin enforces the uncommitted transaction exit barrier before closing the active
// database connection and returning to the login screen. Returns true if logout proceeded immediately,
// or false if blocked by pending uncommitted changes.
func attemptBackToLogin(app *tview.Application, db *sql.DB) bool {
	performLogout := func() {
		ResetTransactionState()
		if db != nil {
			_ = db.Close()
		}
		CloseActiveTransport()
		User = ""
		Pass = ""
		Host = ""
		Port = ""
		user = ""
		pass = ""
		host = ""
		port = ""
		if app != nil {
			ShowConnectionForm(app, "", "", "", "")
		}
	}

	if GetUncommittedTxCount() > 0 {
		PromptUncommittedChangesModal(app, "exit to connection screen",
			func() {
				_, _ = CommitActiveTx(app)
				performLogout()
			},
			func() {
				_, _ = RollbackActiveTx(app)
				performLogout()
			},
			nil,
		)
		return false
	}

	performLogout()
	return true
}

func ShowDatabaseList(app *tview.Application, db *sql.DB) {
	ActiveScreen = "dblist"
	ActiveLoginDB = db

	list := tview.NewList().ShowSecondaryText(false)
	StyleBox(list.Box, "Available Databases", true)
	list.SetBackgroundColor(CurrentTheme.SurfaceBg)
	StyleList(list)

	searchInput := tview.NewInputField()
	searchInput.
		SetLabel(" Filter: ").
		SetLabelColor(CurrentTheme.AccentPrimary).
		SetFieldWidth(30).
		SetPlaceholder("Type database name...").
		SetFieldBackgroundColor(CurrentTheme.FieldBg).
		SetFieldTextColor(CurrentTheme.TextPrimary)
	StyleBox(searchInput.Box, "Search", false)

	var dbNames []string
	backToLogin := func() {
		attemptBackToLogin(app, db)
	}

	filtered := func(filter string) {
		list.Clear()
		for _, name := range dbNames {
			if strings.Contains(strings.ToLower(name), strings.ToLower(filter)) {
				dbCopy := name
				list.AddItem("  "+dbCopy, "Press Enter to open database", 0, func() {
					UseDatabase(app, db, dbCopy)
				})
			}
		}
		list.AddItem("  [ Back to Login ]", "Return to connection screen", 'b', func() {
			backToLogin()
		})
	}

	dbListQuery := "SHOW DATABASES"
	if ActiveEngine == dbs.EnginePostgres {
		dbListQuery = "SELECT datname FROM pg_database WHERE datistemplate = false AND datallowconn = true ORDER BY datname"
	}
	rows, err := db.Query(dbListQuery)
	if err != nil {
		list.AddItem("  Error: "+err.Error(), "", 0, nil)
	} else {
		defer rows.Close()
		var dbName string
		for rows.Next() {
			rows.Scan(&dbName)
			dbNames = append(dbNames, dbName)
		}
		filtered("")
	}

	searchInput.SetChangedFunc(func(text string) {
		filtered(text)
	})

	statusBar := tview.NewTextView().
		SetText(FormatThemeMarkup(" [cyan]↑/↓ / TAB[-] Navigate List • [lime]ENTER[-] Open Database • [aqua]F12[-] Theme • [yellow]ESC[-] Back to Login")).
		SetTextAlign(tview.AlignCenter).
		SetDynamicColors(true).
		SetBackgroundColor(CurrentTheme.HeaderBg)

	searchInput.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyF12 {
			showThemePickerModal(app)
			return nil
		}
		if event.Key() == tcell.KeyTab || event.Key() == tcell.KeyDown {
			app.SetFocus(list)
			return nil
		}
		if event.Key() == tcell.KeyEnter {
			if list.GetItemCount() > 0 {
				cur := list.GetCurrentItem()
				if cur >= 0 {
					mainText, _ := list.GetItemText(cur)
					if strings.Contains(mainText, "Back to Login") {
						backToLogin()
						return nil
					} else {
						for _, dbName := range dbNames {
							if strings.Contains(mainText, dbName) {
								UseDatabase(app, db, dbName)
								return nil
							}
						}
					}
				}
			}
			return nil
		}
		if event.Key() == tcell.KeyEscape {
			backToLogin()
			return nil
		}
		return event
	})

	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyF12 {
			showThemePickerModal(app)
			return nil
		}
		if event.Key() == tcell.KeyTab || event.Key() == tcell.KeyBacktab {
			app.SetFocus(searchInput)
			return nil
		}
		if event.Key() == tcell.KeyEscape {
			backToLogin()
			return nil
		}
		return event
	})

	layout := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(searchInput, 3, 0, true).
		AddItem(list, 0, 1, false).
		AddItem(statusBar, 1, 0, false)

	app.SetRoot(layout, true).SetFocus(searchInput)
}
