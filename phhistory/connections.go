// phhistory/connections.go
package phhistory

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// EncryptionPrefix identifies encrypted password strings in stored profiles.
	EncryptionPrefix = "enc:v1:aes-gcm:"
	// NonceSize defines standard AES-GCM nonce size (96 bits / 12 bytes).
	NonceSize = 12
	// KeySize defines AES-256 key size in bytes.
	KeySize = 32
	// KeyFileName is the local secret seed file stored in user's home directory.
	KeyFileName = ".pheri_key"
	// AuthContext is the associated authenticated data bound to the AES-GCM cipher.
	AuthContext = "pheri-connection-profile-v1"
)

var (
	masterKeyMu                 sync.RWMutex
	cachedMasterKey             []byte
	connectionsFilePathOverride string
	keyFilePathOverride         string
)

type ConnectionProfile struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Engine      string    `json:"engine,omitempty"` // "mysql" (default) or "postgres"
	Host        string    `json:"host"`
	Port        string    `json:"port"`
	User        string    `json:"user"`
	Pass        string    `json:"pass"`
	Database    string    `json:"database,omitempty"` // Initial database (primarily PostgreSQL)
	Environment string    `json:"environment"`        // "DEV", "STAGING", "PROD"
	ReadOnly    bool      `json:"read_only"`
	LastUsed    time.Time `json:"last_used"`

	// SSH bastion tunnel settings (PHERI-20). All omitempty so legacy files remain valid.
	SSHEnabled       bool   `json:"ssh_enabled,omitempty"`
	SSHHost          string `json:"ssh_host,omitempty"`
	SSHPort          string `json:"ssh_port,omitempty"`
	SSHUser          string `json:"ssh_user,omitempty"`
	SSHPass          string `json:"ssh_pass,omitempty"`
	SSHKeyPath       string `json:"ssh_key_path,omitempty"`
	SSHKeyPassphrase string `json:"ssh_key_passphrase,omitempty"`

	// SSL/TLS settings (PHERI-21). Empty TLSMode means Disable, so legacy files remain valid.
	TLSMode     string `json:"tls_mode,omitempty"`
	TLSCAPath   string `json:"tls_ca_path,omitempty"`
	TLSCertPath string `json:"tls_cert_path,omitempty"`
	TLSKeyPath  string `json:"tls_key_path,omitempty"`

	// Unix domain socket settings (PHERI-22). All omitempty so legacy files remain valid.
	SocketEnabled bool   `json:"socket_enabled,omitempty"`
	SocketPath    string `json:"socket_path,omitempty"`
}

// secretFields returns pointers to every credential field that must be encrypted at rest.
func (p *ConnectionProfile) secretFields() []*string {
	return []*string{&p.Pass, &p.SSHPass, &p.SSHKeyPassphrase}
}

// ProfileID returns the stable identifier for a profile: user@host:port (prefixed with
// postgres:// for PostgreSQL), suffixed with the bastion when SSH tunneling is enabled so
// the same DB via different engines or bastions doesn't collide.
func ProfileID(p ConnectionProfile) string {
	id := fmt.Sprintf("%s@%s:%s", p.User, p.Host, p.Port)
	if p.SocketEnabled && p.SocketPath != "" {
		// A socket connection ignores Host/Port, so they must not form the identity.
		id = fmt.Sprintf("%s@unix(%s)", p.User, p.SocketPath)
	}
	eng := strings.ToLower(strings.TrimSpace(p.Engine))
	if eng == "postgres" || eng == "postgresql" || eng == "pg" {
		id = "postgres://" + id
		if db := strings.TrimSpace(p.Database); db != "" {
			id += "/" + db
		}
	}
	if p.SSHEnabled && p.SSHHost != "" {
		id += fmt.Sprintf(" via %s@%s", p.SSHUser, p.SSHHost)
	}
	return id
}

func getConnectionsFilePath() string {
	if connectionsFilePathOverride != "" {
		return connectionsFilePathOverride
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = "."
	}
	return filepath.Join(homeDir, ".pheri_connections.json")
}

func getKeyFilePath() string {
	if keyFilePathOverride != "" {
		return keyFilePathOverride
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = "."
	}
	return filepath.Join(homeDir, KeyFileName)
}

// ResetMasterKeyCache clears the in-memory cached key (primarily used in testing).
func ResetMasterKeyCache() {
	masterKeyMu.Lock()
	defer masterKeyMu.Unlock()
	cachedMasterKey = nil
}

// getMasterKey derives a 32-byte AES-256 key using machine identity and local CSPRNG seed,
// or the PHERI_MASTER_KEY environment variable if explicitly configured.
func getMasterKey() ([]byte, error) {
	// 1. Environment variable override
	if envKey := os.Getenv("PHERI_MASTER_KEY"); envKey != "" {
		hash := sha256.Sum256([]byte(envKey))
		return hash[:], nil
	}

	masterKeyMu.RLock()
	if len(cachedMasterKey) > 0 {
		k := make([]byte, len(cachedMasterKey))
		copy(k, cachedMasterKey)
		masterKeyMu.RUnlock()
		return k, nil
	}
	masterKeyMu.RUnlock()

	masterKeyMu.Lock()
	defer masterKeyMu.Unlock()

	// Double-check under write lock
	if len(cachedMasterKey) > 0 {
		k := make([]byte, len(cachedMasterKey))
		copy(k, cachedMasterKey)
		return k, nil
	}

	// 2. Local key seed file ~/.pheri_key (permissions 0600)
	keyPath := getKeyFilePath()
	seed, err := os.ReadFile(keyPath)
	if err != nil || len(seed) < KeySize {
		seed = make([]byte, KeySize)
		if _, randErr := io.ReadFull(rand.Reader, seed); randErr != nil {
			return nil, fmt.Errorf("failed to generate random key seed: %w", randErr)
		}
		_ = os.WriteFile(keyPath, seed, 0600)
	}

	// 3. Machine identity factors
	homeDir, _ := os.UserHomeDir()
	hostname, _ := os.Hostname()

	// 4. Derive machine-bound 32-byte key via SHA-256
	h := sha256.New()
	h.Write(seed)
	h.Write([]byte(hostname))
	h.Write([]byte(homeDir))
	derivedKey := h.Sum(nil)

	cachedMasterKey = make([]byte, len(derivedKey))
	copy(cachedMasterKey, derivedKey)

	return derivedKey, nil
}

// EncryptPassword encrypts a plaintext password string using AES-256-GCM.
// Returns "enc:v1:aes-gcm:<base64-encoded(nonce+ciphertext+tag)>".
// Empty strings are returned unchanged.
func EncryptPassword(plainText string) (string, error) {
	if plainText == "" {
		return "", nil
	}
	if strings.HasPrefix(plainText, EncryptionPrefix) {
		return plainText, nil
	}

	key, err := getMasterKey()
	if err != nil {
		return "", fmt.Errorf("master key derivation failed: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("failed to create AES cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM block cipher: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("failed to generate random nonce: %w", err)
	}

	// Seal appends ciphertext and authentication tag to nonce
	sealed := gcm.Seal(nonce, nonce, []byte(plainText), []byte(AuthContext))
	encoded := base64.StdEncoding.EncodeToString(sealed)
	return EncryptionPrefix + encoded, nil
}

// DecryptPassword decrypts a stored password string.
// If the input is not prefixed with "enc:v1:aes-gcm:", it is returned as-is for backward compatibility.
func DecryptPassword(cipherText string) (string, error) {
	if cipherText == "" {
		return "", nil
	}
	if !strings.HasPrefix(cipherText, EncryptionPrefix) {
		// Legacy unencrypted plaintext password
		return cipherText, nil
	}

	encoded := strings.TrimPrefix(cipherText, EncryptionPrefix)
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("invalid base64 ciphertext: %w", err)
	}

	key, err := getMasterKey()
	if err != nil {
		return "", fmt.Errorf("master key derivation failed: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("failed to create AES cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM block cipher: %w", err)
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", errors.New("ciphertext payload too short")
	}

	nonce, actualCiphertext := data[:nonceSize], data[nonceSize:]
	plainTextBytes, err := gcm.Open(nil, nonce, actualCiphertext, []byte(AuthContext))
	if err != nil {
		return "", fmt.Errorf("decryption failed (authentication tag mismatch or key changed): %w", err)
	}

	return string(plainTextBytes), nil
}

// writeProfilesToDisk encrypts all passwords and serializes profiles to disk with 0600 permissions.
func writeProfilesToDisk(filePath string, profiles []ConnectionProfile) error {
	diskProfiles := make([]ConnectionProfile, len(profiles))
	copy(diskProfiles, profiles)

	for i := range diskProfiles {
		for _, field := range diskProfiles[i].secretFields() {
			if *field != "" && !strings.HasPrefix(*field, EncryptionPrefix) {
				if enc, err := EncryptPassword(*field); err == nil {
					*field = enc
				}
			}
		}
	}

	data, err := json.MarshalIndent(diskProfiles, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(filePath, data, 0600)
}

// LoadSavedConnections reads all saved connection profiles and decrypts stored passwords.
// If any legacy plaintext passwords are found on disk, they are automatically migrated to encrypted format.
func LoadSavedConnections() ([]ConnectionProfile, error) {
	filePath := getConnectionsFilePath()
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		return []ConnectionProfile{}, nil
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	var profiles []ConnectionProfile
	err = json.Unmarshal(data, &profiles)
	if err != nil {
		return []ConnectionProfile{}, nil
	}

	needsMigration := false
	for i := range profiles {
		if profiles[i].Environment == "" {
			profiles[i].Environment = "DEV"
		}
		for _, field := range profiles[i].secretFields() {
			raw := *field
			if raw == "" {
				continue
			}
			if !strings.HasPrefix(raw, EncryptionPrefix) {
				needsMigration = true
			}
			decrypted, decErr := DecryptPassword(raw)
			if decErr != nil {
				// Failed to decrypt (e.g. key mismatch or corruption), blank out
				*field = ""
			} else {
				*field = decrypted
			}
		}
	}

	if needsMigration {
		_ = writeProfilesToDisk(filePath, profiles)
	}

	return profiles, nil
}

// SaveConnectionProfile adds or updates a saved profile, encrypting credentials on disk.
func SaveConnectionProfile(host, port, user, pass, env string, readOnly bool) error {
	return SaveNamedConnectionProfile("", host, port, user, pass, env, readOnly)
}

// SaveNamedConnectionProfile adds or updates a profile with an optional custom display name.
func SaveNamedConnectionProfile(customName, host, port, user, pass, env string, readOnly bool) error {
	return SaveProfile(ConnectionProfile{
		Name:        customName,
		Host:        host,
		Port:        port,
		User:        user,
		Pass:        pass,
		Environment: env,
		ReadOnly:    readOnly,
	})
}

// SaveProfile adds or updates a full profile (including SSH tunnel settings), matching an
// existing entry by ID or by custom display name. ID and LastUsed are computed here.
func SaveProfile(p ConnectionProfile) error {
	if p.Environment == "" {
		p.Environment = "DEV"
	}
	if !p.SSHEnabled {
		p.SSHHost, p.SSHPort, p.SSHUser, p.SSHPass, p.SSHKeyPath, p.SSHKeyPassphrase = "", "", "", "", "", ""
	}
	if !p.SocketEnabled {
		p.SocketPath = ""
	}

	profiles, _ := LoadSavedConnections()

	customName := strings.TrimSpace(p.Name)
	p.ID = ProfileID(p)
	p.Name = customName
	if p.Name == "" {
		p.Name = p.ID
	}
	p.LastUsed = time.Now()

	updated := false
	for i, existing := range profiles {
		if existing.ID == p.ID || (customName != "" && existing.Name == customName) {
			profiles[i] = p
			updated = true
			break
		}
	}

	if !updated {
		profiles = append([]ConnectionProfile{p}, profiles...)
	}

	filePath := getConnectionsFilePath()
	return writeProfilesToDisk(filePath, profiles)
}

// DeleteConnectionProfile removes a profile by ID and writes encrypted profiles to disk.
func DeleteConnectionProfile(id string) error {
	profiles, _ := LoadSavedConnections()
	var newProfiles []ConnectionProfile
	for _, p := range profiles {
		if p.ID != id {
			newProfiles = append(newProfiles, p)
		}
	}

	filePath := getConnectionsFilePath()
	return writeProfilesToDisk(filePath, newProfiles)
}
