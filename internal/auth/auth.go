// Package auth provides password hashing, token generation and input
// validation shared by the p2page server.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

const (
	argonMemory  = 64 * 1024
	argonTime    = 2
	argonThreads = 2
	argonKeyLen  = 32
	argonSaltLen = 16
)

var (
	// UsernameRegexp restricts usernames to ASCII letters and digits because
	// they become part of the public hostname (<app>-<username>.<domain>).
	UsernameRegexp = regexp.MustCompile(`^[A-Za-z0-9]{1,32}$`)
	// AppnameRegexp restricts application names for the same reason.
	AppnameRegexp = regexp.MustCompile(`^[A-Za-z0-9]{1,32}$`)
)

// HashPassword hashes a password with Argon2id and returns a self-describing
// PHC-like string.
func HashPassword(password string) (string, error) {
	if len(password) == 0 || len(password) > 256 {
		return "", errors.New("invalid password length")
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword checks password against an encoded Argon2id hash. Legacy
// bcrypt hashes are also accepted so databases migrated from older P2Page
// releases keep working; callers can upgrade them after a successful login.
func VerifyPassword(password, encoded string) bool {
	if strings.HasPrefix(encoded, "$2a$") || strings.HasPrefix(encoded, "$2b$") || strings.HasPrefix(encoded, "$2y$") {
		return bcrypt.CompareHashAndPassword([]byte(encoded), []byte(password)) == nil
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	var memory, iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false
	}
	if memory == 0 || memory > 1024*1024 || iterations == 0 || iterations > 20 || threads == 0 || threads > 16 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 || len(expected) > 64 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// NeedsPasswordRehash reports whether an encoded hash uses a legacy format
// that should be upgraded to Argon2id after a successful login.
func NeedsPasswordRehash(encoded string) bool {
	return strings.HasPrefix(encoded, "$2a$") || strings.HasPrefix(encoded, "$2b$") || strings.HasPrefix(encoded, "$2y$")
}

// RandomToken returns n random bytes encoded as unpadded base64url.
func RandomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// NewClientToken creates a client access token with an identifiable prefix.
func NewClientToken() (string, error) {
	tok, err := RandomToken(32)
	if err != nil {
		return "", err
	}
	return "p2p_" + tok, nil
}

// HashToken returns the hex SHA-256 digest used to store bearer/session
// tokens in the database. Plaintext tokens are never persisted.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// TokenHint returns a short non-sensitive prefix/suffix hint for the UI.
func TokenHint(token string) string {
	if len(token) <= 12 {
		return strings.Repeat("•", len(token))
	}
	return token[:8] + "…" + token[len(token)-4:]
}

// NewInviteCode creates a human-friendly invitation code.
func NewInviteCode() (string, error) {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)
	return "P2P-" + enc[0:4] + "-" + enc[4:8] + "-" + enc[8:12] + "-" + enc[12:16], nil
}

// NormalizeInviteCode canonicalises user input for invitation lookups.
func NormalizeInviteCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

// NormalizeUsername lowercases and validates a username.
func NormalizeUsername(username string) (string, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if !UsernameRegexp.MatchString(username) {
		return "", errors.New("用户名只能由字母和数字组成（1-32 位）")
	}
	return username, nil
}

// NormalizeAppname lowercases and validates an application name.
func NormalizeAppname(appname string) (string, error) {
	appname = strings.ToLower(strings.TrimSpace(appname))
	if !AppnameRegexp.MatchString(appname) {
		return "", errors.New("应用名称只能由字母和数字组成（1-32 位）")
	}
	return appname, nil
}

// ValidatePassword enforces a reasonable minimum password length.
func ValidatePassword(password string) error {
	if len(password) < 8 {
		return errors.New("密码长度至少为 8 位")
	}
	if len(password) > 128 {
		return errors.New("密码长度不能超过 128 位")
	}
	return nil
}

// ParseUintID parses a positive decimal identifier.
func ParseUintID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("无效的 ID")
	}
	return id, nil
}
