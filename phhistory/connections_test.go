// phhistory/connections_test.go
package phhistory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupTestEnv(t *testing.T) string {
	tempDir := t.TempDir()
	connectionsFilePathOverride = filepath.Join(tempDir, ".pheri_connections.json")
	keyFilePathOverride = filepath.Join(tempDir, ".pheri_key")
	ResetMasterKeyCache()

	t.Cleanup(func() {
		connectionsFilePathOverride = ""
		keyFilePathOverride = ""
		ResetMasterKeyCache()
	})
	return tempDir
}

func TestEncryptDecryptPassword_Roundtrip(t *testing.T) {
	setupTestEnv(t)

	testPasswords := []string{
		"simplePassword123",
		"complex!@#$%^&*()_+-=[]{}|;':,./<>?",
		"with spaces and tabs\t\n",
		"unicode_密码_mypass_🔐",
		strings.Repeat("aLongPasswordWithRepeatedCharacters", 50),
	}

	for _, original := range testPasswords {
		encrypted, err := EncryptPassword(original)
		if err != nil {
			t.Fatalf("EncryptPassword failed for %q: %v", original, err)
		}

		if !strings.HasPrefix(encrypted, EncryptionPrefix) {
			t.Errorf("expected encrypted string to have prefix %q, got: %s", EncryptionPrefix, encrypted)
		}

		decrypted, err := DecryptPassword(encrypted)
		if err != nil {
			t.Fatalf("DecryptPassword failed for %q: %v", original, err)
		}

		if decrypted != original {
			t.Errorf("roundtrip mismatch: expected %q, got %q", original, decrypted)
		}
	}
}

func TestBlankPasswordHandling(t *testing.T) {
	setupTestEnv(t)

	enc, err := EncryptPassword("")
	if err != nil {
		t.Fatalf("EncryptPassword with empty string returned error: %v", err)
	}
	if enc != "" {
		t.Errorf("expected empty string to remain empty, got %q", enc)
	}

	dec, err := DecryptPassword("")
	if err != nil {
		t.Fatalf("DecryptPassword with empty string returned error: %v", err)
	}
	if dec != "" {
		t.Errorf("expected empty string to remain empty, got %q", dec)
	}
}

func TestLegacyPlaintextCompatibility(t *testing.T) {
	setupTestEnv(t)

	legacyPasswords := []string{
		"rootpassword",
		"my_legacy_plain_secret",
		"admin@123",
	}

	for _, p := range legacyPasswords {
		dec, err := DecryptPassword(p)
		if err != nil {
			t.Fatalf("DecryptPassword failed on legacy plaintext: %v", err)
		}
		if dec != p {
			t.Errorf("expected legacy plaintext %q to be returned unchanged, got %q", p, dec)
		}
	}
}

func TestEncryptPassword_Idempotent(t *testing.T) {
	setupTestEnv(t)

	pass := "mySecretKey"
	enc1, err := EncryptPassword(pass)
	if err != nil {
		t.Fatalf("EncryptPassword failed: %v", err)
	}

	enc2, err := EncryptPassword(enc1)
	if err != nil {
		t.Fatalf("EncryptPassword second invocation failed: %v", err)
	}

	if enc1 != enc2 {
		t.Errorf("expected EncryptPassword to be idempotent on already-encrypted strings")
	}
}

func TestDecryptPassword_TamperedCiphertext(t *testing.T) {
	setupTestEnv(t)

	// 1. Invalid base64
	_, err := DecryptPassword(EncryptionPrefix + "not_valid_base64!@#$")
	if err == nil {
		t.Error("expected error on invalid base64, got nil")
	}

	// 2. Too short (less than nonce + tag)
	_, err = DecryptPassword(EncryptionPrefix + "AAAA")
	if err == nil {
		t.Error("expected error on payload too short, got nil")
	}

	// 3. Corrupted tag / ciphertext
	validEnc, err := EncryptPassword("correct_secret")
	if err != nil {
		t.Fatalf("EncryptPassword failed: %v", err)
	}

	tampered := validEnc[:len(validEnc)-4] + "XXXX"
	_, err = DecryptPassword(tampered)
	if err == nil {
		t.Error("expected error on tampered authentication tag, got nil")
	}
}

func TestMasterKey_EnvOverride(t *testing.T) {
	setupTestEnv(t)
	t.Setenv("PHERI_MASTER_KEY", "custom-org-passphrase-2026")
	ResetMasterKeyCache()

	secret := "production_db_password"
	enc, err := EncryptPassword(secret)
	if err != nil {
		t.Fatalf("EncryptPassword with env master key failed: %v", err)
	}

	dec, err := DecryptPassword(enc)
	if err != nil {
		t.Fatalf("DecryptPassword with matching env master key failed: %v", err)
	}
	if dec != secret {
		t.Errorf("expected %q, got %q", secret, dec)
	}

	// Change key to different master key
	t.Setenv("PHERI_MASTER_KEY", "wrong-passphrase")
	ResetMasterKeyCache()
	_, err = DecryptPassword(enc)
	if err == nil {
		t.Error("expected decryption failure with wrong master key, got nil")
	}
}

func TestFilePersistenceAndAutoMigration(t *testing.T) {
	setupTestEnv(t)

	// 1. Write legacy plaintext profiles directly to disk
	legacyProfiles := []ConnectionProfile{
		{
			ID:          "root@127.0.0.1:3306",
			Name:        "root@127.0.0.1:3306",
			Host:        "127.0.0.1",
			Port:        "3306",
			User:        "root",
			Pass:        "plain_text_password_123",
			Environment: "DEV",
			ReadOnly:    false,
			LastUsed:    time.Now(),
		},
		{
			ID:          "guest@10.0.0.1:3306",
			Name:        "guest@10.0.0.1:3306",
			Host:        "10.0.0.1",
			Port:        "3306",
			User:        "guest",
			Pass:        "", // blank password
			Environment: "STAGING",
			ReadOnly:    true,
			LastUsed:    time.Now(),
		},
	}

	rawBytes, err := json.MarshalIndent(legacyProfiles, "", "  ")
	if err != nil {
		t.Fatalf("failed to marshal legacy profiles: %v", err)
	}
	if err := os.WriteFile(connectionsFilePathOverride, rawBytes, 0600); err != nil {
		t.Fatalf("failed to write temp file: %v", err)
	}

	// 2. Load profiles via LoadSavedConnections (which triggers auto-migration)
	loaded, err := LoadSavedConnections()
	if err != nil {
		t.Fatalf("LoadSavedConnections failed: %v", err)
	}

	if len(loaded) != 2 {
		t.Fatalf("expected 2 profiles loaded, got %d", len(loaded))
	}
	if loaded[0].Pass != "plain_text_password_123" {
		t.Errorf("expected decrypted pass in memory, got: %s", loaded[0].Pass)
	}
	if loaded[1].Pass != "" {
		t.Errorf("expected blank pass in memory, got: %s", loaded[1].Pass)
	}

	// 3. Inspect raw file on disk: verify pass is now encrypted
	diskBytes, err := os.ReadFile(connectionsFilePathOverride)
	if err != nil {
		t.Fatalf("failed to read disk file: %v", err)
	}

	var diskProfiles []ConnectionProfile
	if err := json.Unmarshal(diskBytes, &diskProfiles); err != nil {
		t.Fatalf("failed to unmarshal disk profiles: %v", err)
	}

	if !strings.HasPrefix(diskProfiles[0].Pass, EncryptionPrefix) {
		t.Errorf("expected disk file to contain encrypted password %q, got: %s", EncryptionPrefix, diskProfiles[0].Pass)
	}
	if diskProfiles[1].Pass != "" {
		t.Errorf("expected blank password on disk, got: %s", diskProfiles[1].Pass)
	}

	// 4. Save a new profile using SaveConnectionProfile
	err = SaveConnectionProfile("db.internal", "3307", "appuser", "superAppSecret", "PROD", true)
	if err != nil {
		t.Fatalf("SaveConnectionProfile failed: %v", err)
	}

	// 5. Reload and verify
	reloaded, err := LoadSavedConnections()
	if err != nil {
		t.Fatalf("LoadSavedConnections after save failed: %v", err)
	}
	if len(reloaded) != 3 {
		t.Fatalf("expected 3 profiles, got %d", len(reloaded))
	}

	var appProf *ConnectionProfile
	for i := range reloaded {
		if reloaded[i].User == "appuser" {
			appProf = &reloaded[i]
			break
		}
	}
	if appProf == nil {
		t.Fatal("could not find newly saved profile")
	}
	if appProf.Pass != "superAppSecret" {
		t.Errorf("expected decrypted password %q, got %q", "superAppSecret", appProf.Pass)
	}
	if appProf.Environment != "PROD" {
		t.Errorf("expected environment PROD, got %s", appProf.Environment)
	}
	if !appProf.ReadOnly {
		t.Errorf("expected ReadOnly true")
	}

	// 6. Delete profile
	err = DeleteConnectionProfile(appProf.ID)
	if err != nil {
		t.Fatalf("DeleteConnectionProfile failed: %v", err)
	}

	afterDelete, err := LoadSavedConnections()
	if err != nil {
		t.Fatalf("LoadSavedConnections after delete failed: %v", err)
	}
	if len(afterDelete) != 2 {
		t.Errorf("expected 2 profiles after delete, got %d", len(afterDelete))
	}
}

func TestSSHProfile_RoundtripAndEncryptedAtRest(t *testing.T) {
	setupTestEnv(t)

	prof := ConnectionProfile{
		Name:             "rds-prod",
		Host:             "mydb.abc123.us-east-1.rds.amazonaws.com",
		Port:             "3306",
		User:             "app",
		Pass:             "dbSecret!",
		Environment:      "PROD",
		SSHEnabled:       true,
		SSHHost:          "bastion.example.com",
		SSHPort:          "2222",
		SSHUser:          "ec2-user",
		SSHPass:          "sshSecret!",
		SSHKeyPath:       "~/.ssh/id_ed25519",
		SSHKeyPassphrase: "keyPhrase!",
	}
	if err := SaveProfile(prof); err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}

	raw, err := os.ReadFile(connectionsFilePathOverride)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	for _, secret := range []string{"dbSecret!", "sshSecret!", "keyPhrase!"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("plaintext secret %q found on disk", secret)
		}
	}

	loaded, err := LoadSavedConnections()
	if err != nil || len(loaded) != 1 {
		t.Fatalf("expected 1 profile, got %d (err=%v)", len(loaded), err)
	}
	got := loaded[0]
	if !got.SSHEnabled || got.SSHHost != "bastion.example.com" || got.SSHPort != "2222" ||
		got.SSHUser != "ec2-user" || got.SSHKeyPath != "~/.ssh/id_ed25519" {
		t.Errorf("SSH fields not round-tripped: %+v", got)
	}
	if got.SSHPass != "sshSecret!" || got.SSHKeyPassphrase != "keyPhrase!" || got.Pass != "dbSecret!" {
		t.Errorf("secrets not decrypted correctly: %+v", got)
	}
	wantID := "app@mydb.abc123.us-east-1.rds.amazonaws.com:3306 via ec2-user@bastion.example.com"
	if got.ID != wantID {
		t.Errorf("expected ID %q, got %q", wantID, got.ID)
	}
}

func TestSSHProfile_DisabledClearsSSHFieldsAndKeepsPlainID(t *testing.T) {
	setupTestEnv(t)

	if err := SaveProfile(ConnectionProfile{
		Host: "10.0.0.5", Port: "3306", User: "root",
		SSHEnabled: false, SSHHost: "leftover", SSHPass: "leftover",
	}); err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}
	loaded, _ := LoadSavedConnections()
	if len(loaded) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(loaded))
	}
	if loaded[0].ID != "root@10.0.0.5:3306" {
		t.Errorf("unexpected ID %q", loaded[0].ID)
	}
	if loaded[0].SSHHost != "" || loaded[0].SSHPass != "" {
		t.Errorf("expected SSH fields cleared when tunnel disabled, got %+v", loaded[0])
	}
}

func TestLegacyProfileWithoutSSHFields(t *testing.T) {
	setupTestEnv(t)

	legacy := `[{"id":"root@127.0.0.1:3306","name":"local","host":"127.0.0.1","port":"3306","user":"root","pass":"","environment":"DEV","read_only":false,"last_used":"2025-01-01T00:00:00Z"}]`
	if err := os.WriteFile(connectionsFilePathOverride, []byte(legacy), 0600); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}
	loaded, err := LoadSavedConnections()
	if err != nil || len(loaded) != 1 {
		t.Fatalf("expected 1 legacy profile, got %d (err=%v)", len(loaded), err)
	}
	if loaded[0].SSHEnabled || loaded[0].SSHHost != "" {
		t.Errorf("legacy profile should load with SSH disabled, got %+v", loaded[0])
	}
	if loaded[0].TLSMode != "" || loaded[0].TLSCAPath != "" {
		t.Errorf("legacy profile should load with TLS unset (Disable), got %+v", loaded[0])
	}
	if loaded[0].SocketEnabled || loaded[0].SocketPath != "" {
		t.Errorf("legacy profile should load with the socket off, got %+v", loaded[0])
	}
}

func TestSocketProfile_RoundtripAndIdentity(t *testing.T) {
	setupTestEnv(t)

	if err := SaveProfile(ConnectionProfile{
		Name: "local-socket", Host: "127.0.0.1", Port: "3306", User: "root", Pass: "dbSecret!",
		SocketEnabled: true, SocketPath: "/var/run/mysqld/mysqld.sock",
	}); err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}
	loaded, err := LoadSavedConnections()
	if err != nil || len(loaded) != 1 {
		t.Fatalf("expected 1 profile, got %d (err=%v)", len(loaded), err)
	}
	got := loaded[0]
	if !got.SocketEnabled || got.SocketPath != "/var/run/mysqld/mysqld.sock" {
		t.Errorf("socket fields not round-tripped: %+v", got)
	}
	if got.Pass != "dbSecret!" {
		t.Errorf("password not decrypted: %+v", got)
	}
	// Host/Port are ignored for a socket, so they must not form the identity.
	if want := "root@unix(/var/run/mysqld/mysqld.sock)"; got.ID != want {
		t.Errorf("ID = %q, want %q", got.ID, want)
	}
}

func TestSocketProfile_DisabledClearsPathAndKeepsPlainID(t *testing.T) {
	setupTestEnv(t)

	if err := SaveProfile(ConnectionProfile{
		Host: "10.0.0.5", Port: "3306", User: "root",
		SocketEnabled: false, SocketPath: "/leftover.sock",
	}); err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}
	loaded, _ := LoadSavedConnections()
	if len(loaded) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(loaded))
	}
	if loaded[0].SocketPath != "" {
		t.Errorf("expected the socket path cleared when disabled, got %+v", loaded[0])
	}
	if loaded[0].ID != "root@10.0.0.5:3306" {
		t.Errorf("unexpected ID %q", loaded[0].ID)
	}
}

func TestSocketProfile_SeparateIdentityFromTCP(t *testing.T) {
	setupTestEnv(t)

	base := ConnectionProfile{Host: "127.0.0.1", Port: "3306", User: "root"}
	if err := SaveProfile(base); err != nil {
		t.Fatal(err)
	}
	sock := base
	sock.SocketEnabled, sock.SocketPath = true, "/tmp/mysql.sock"
	if err := SaveProfile(sock); err != nil {
		t.Fatal(err)
	}

	loaded, _ := LoadSavedConnections()
	if len(loaded) != 2 {
		t.Fatalf("socket and TCP profiles for the same user/host must not collide, got %d: %+v", len(loaded), loaded)
	}
}

func TestTLSProfile_Roundtrip(t *testing.T) {
	setupTestEnv(t)

	if err := SaveProfile(ConnectionProfile{
		Name: "rds-tls", Host: "mydb.rds.amazonaws.com", Port: "3306", User: "app", Pass: "dbSecret!",
		TLSMode: "Verify-Full", TLSCAPath: "~/certs/global-bundle.pem",
		TLSCertPath: "~/certs/client.crt", TLSKeyPath: "~/certs/client.key",
	}); err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}
	loaded, err := LoadSavedConnections()
	if err != nil || len(loaded) != 1 {
		t.Fatalf("expected 1 profile, got %d (err=%v)", len(loaded), err)
	}
	got := loaded[0]
	if got.TLSMode != "Verify-Full" || got.TLSCAPath != "~/certs/global-bundle.pem" ||
		got.TLSCertPath != "~/certs/client.crt" || got.TLSKeyPath != "~/certs/client.key" {
		t.Errorf("TLS fields not round-tripped: %+v", got)
	}
	if got.ID != "app@mydb.rds.amazonaws.com:3306" {
		t.Errorf("TLS must not change the profile ID, got %q", got.ID)
	}
}

func TestPostgresProfile_RoundtripAndSeparateIdentity(t *testing.T) {
	setupTestEnv(t)

	if err := SaveProfile(ConnectionProfile{
		Name: "local-mysql", Engine: "mysql", Host: "127.0.0.1", Port: "3306", User: "admin", Pass: "pw1",
	}); err != nil {
		t.Fatalf("SaveProfile mysql failed: %v", err)
	}
	if err := SaveProfile(ConnectionProfile{
		Name: "local-pg", Engine: "postgres", Host: "127.0.0.1", Port: "5432", User: "admin", Pass: "pw2", Database: "appdb",
	}); err != nil {
		t.Fatalf("SaveProfile postgres failed: %v", err)
	}

	loaded, err := LoadSavedConnections()
	if err != nil || len(loaded) != 2 {
		t.Fatalf("expected 2 profiles without collision, got %d (err=%v)", len(loaded), err)
	}

	var pg *ConnectionProfile
	for i := range loaded {
		if loaded[i].Engine == "postgres" {
			pg = &loaded[i]
		}
	}
	if pg == nil {
		t.Fatalf("missing postgres profile: %+v", loaded)
	}
	if pg.Database != "appdb" || pg.Pass != "pw2" {
		t.Errorf("unexpected postgres profile fields: %+v", *pg)
	}
	if pg.ID != "postgres://admin@127.0.0.1:5432/appdb" {
		t.Errorf("unexpected postgres ProfileID: %q", pg.ID)
	}
}
