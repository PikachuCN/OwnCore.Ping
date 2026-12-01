package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"owncore.ping/internal/model"
)

const passwordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

type sessionPayload struct {
	Username string `json:"u"`
	ExpUnix  int64  `json:"exp"`
}

// EnsureBootstrapAdmin guarantees at least one admin user exists on first boot.
// When no admin exists and envPass is empty, it generates a cryptographically random
// strong password and returns it once in generatedPassword so main.go can print it to logs.
func (s *Store) EnsureBootstrapAdmin(ctx context.Context, envUser, envPass string) (username string, generatedPassword string, created bool, err error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var existingUser string
	err = s.writeDB.QueryRowContext(ctx, `SELECT username FROM admin_users ORDER BY id ASC LIMIT 1`).Scan(&existingUser)
	if err == nil {
		return existingUser, "", false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", "", false, fmt.Errorf("check admin users: %w", err)
	}

	username = strings.TrimSpace(envUser)
	if username == "" {
		username = "admin"
	}

	rawPass := strings.TrimSpace(envPass)
	if rawPass == "" {
		rawPass, err = generateRandomPassword(18)
		if err != nil {
			return "", "", false, fmt.Errorf("generate bootstrap password: %w", err)
		}
		generatedPassword = rawPass
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(rawPass), bcrypt.DefaultCost)
	if err != nil {
		return "", "", false, fmt.Errorf("hash bootstrap password: %w", err)
	}

	nowStr := nowRFC3339()
	if _, err := s.writeDB.ExecContext(ctx,
		`INSERT INTO admin_users (username, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		username, string(hash), nowStr, nowStr,
	); err != nil {
		return "", "", false, fmt.Errorf("insert bootstrap admin: %w", err)
	}

	return username, generatedPassword, true, nil
}

// AuthenticateAdmin verifies an admin username and password against bcrypt hash.
func (s *Store) AuthenticateAdmin(ctx context.Context, username, password string) (*model.AdminUser, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, ErrInvalidCredentials
	}

	var u model.AdminUser
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, username, password_hash, created_at, updated_at FROM admin_users WHERE username = ?`,
		username,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("lookup admin user: %w", err)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}
	return &u, nil
}

// GetAdminByUsername loads an admin user record without exposing its password hash in JSON.
func (s *Store) GetAdminByUsername(ctx context.Context, username string) (*model.AdminUser, error) {
	var u model.AdminUser
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, username, password_hash, created_at, updated_at FROM admin_users WHERE username = ?`,
		strings.TrimSpace(username),
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get admin user: %w", err)
	}
	return &u, nil
}

// ChangeAdminPassword verifies oldPassword and updates the admin's bcrypt password hash.
func (s *Store) ChangeAdminPassword(ctx context.Context, username, oldPassword, newPassword string) error {
	if len(newPassword) < 6 {
		return errors.New("new password must be at least 6 characters")
	}

	u, err := s.AuthenticateAdmin(ctx, username, oldPassword)
	if err != nil {
		return err
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash new password: %w", err)
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err = s.writeDB.ExecContext(ctx,
		`UPDATE admin_users SET password_hash = ?, updated_at = ? WHERE id = ?`,
		string(newHash), nowRFC3339(), u.ID,
	)
	if err != nil {
		return fmt.Errorf("update admin password: %w", err)
	}
	return nil
}

// SignSessionToken produces an HMAC-SHA256 signed session cookie token for the given username.
func (s *Store) SignSessionToken(username string, ttl time.Duration) (string, error) {
	if strings.TrimSpace(username) == "" {
		return "", errors.New("empty username")
	}
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	payload := sessionPayload{
		Username: username,
		ExpUnix:  time.Now().UTC().Add(ttl).Unix(),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(raw)
	sig := s.computeHMAC(encodedPayload)
	return encodedPayload + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// VerifySessionToken validates signature and expiration of a session cookie token.
func (s *Store) VerifySessionToken(token string) (string, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", false
	}
	encodedPayload, encodedSig := parts[0], parts[1]
	sig, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil {
		return "", false
	}
	expected := s.computeHMAC(encodedPayload)
	if !hmac.Equal(sig, expected) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return "", false
	}
	var payload sessionPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", false
	}
	if payload.Username == "" || payload.ExpUnix <= time.Now().UTC().Unix() {
		return "", false
	}
	return payload.Username, true
}

func (s *Store) setSessionSecret(secret []byte) {
	cp := make([]byte, len(secret))
	copy(cp, secret)
	s.secretMu.Lock()
	s.sessionSecret = cp
	s.secretMu.Unlock()
}

func (s *Store) computeHMAC(data string) []byte {
	s.secretMu.RLock()
	secret := s.sessionSecret
	s.secretMu.RUnlock()
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

// HashNodeToken returns the deterministic SHA-256 hex hash of a node bearer token.
func HashNodeToken(plainToken string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(plainToken)))
	return hex.EncodeToString(sum[:])
}

// GenerateNodeToken creates a high-entropy bearer token (ocp_<64 hex>) and its SHA-256 hash.
func GenerateNodeToken() (plain string, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	plain = "ocp_" + hex.EncodeToString(buf)
	return plain, HashNodeToken(plain), nil
}

func generateRandomPassword(length int) (string, error) {
	if length <= 0 {
		length = 16
	}
	maxIdx := big.NewInt(int64(len(passwordAlphabet)))
	out := make([]byte, length)
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		out[i] = passwordAlphabet[n.Int64()]
	}
	return string(out), nil
}
