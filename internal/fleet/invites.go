package fleet

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

// Invites replace hand-written admin curl calls: an admin creates a one-time
// code for an email address, and `ses fleet join <url>/j/<code>` exchanges it
// for that person's API key. Only a hash of the code is stored.

const DefaultInviteTTL = 7 * 24 * time.Hour

var ErrInviteInvalid = errors.New("invite is invalid, expired or already used")

// CreateInvite returns the raw code; it is shown once.
// An admin invite makes the joiner a fleet admin (able to invite others).
func (s *Store) CreateInvite(email string, admin bool, createdBy string, ttl time.Duration) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if ttl <= 0 {
		ttl = DefaultInviteTTL
	}
	buf := make([]byte, 18)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	code := base64.RawURLEncoding.EncodeToString(buf)
	_, err := s.exec(`INSERT INTO invites (code_hash, email, is_admin, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		hashKey(code), email, boolInt(admin), createdBy, now(),
		time.Now().UTC().Add(ttl).Format(time.RFC3339))
	if err != nil {
		return "", err
	}
	return code, nil
}

// RedeemInvite marks the invite used and returns the new user and their raw
// API key. If the email already has a seat (re-invite), its key is rotated,
// so a lost key can be replaced by sending a fresh invite.
func (s *Store) RedeemInvite(code, name string, weeklyBudget int64) (User, string, error) {
	var email, expires string
	var admin int
	err := s.queryRow(`SELECT email, is_admin, expires_at FROM invites
		WHERE code_hash = ? AND used_at IS NULL`, hashKey(code)).Scan(&email, &admin, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrInviteInvalid
	}
	if err != nil {
		return User{}, "", err
	}
	if exp, perr := time.Parse(time.RFC3339, expires); perr != nil || time.Now().After(exp) {
		return User{}, "", ErrInviteInvalid
	}
	// Claim the code first; the guarded UPDATE makes concurrent redeems lose.
	res, err := s.exec(`UPDATE invites SET used_at = ? WHERE code_hash = ? AND used_at IS NULL`, now(), hashKey(code))
	if err != nil {
		return User{}, "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return User{}, "", ErrInviteInvalid
	}

	var existing int64
	err = s.queryRow("SELECT id FROM users WHERE email = ?", email).Scan(&existing)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return s.CreateUser(email, name, weeklyBudget, admin == 1)
	case err != nil:
		return User{}, "", err
	}
	disabled := false
	raw, err := s.UpdateUser(email, nil, &disabled, true) // re-enable, rotate the key
	if err != nil {
		return User{}, "", err
	}
	if admin == 1 {
		if _, err := s.exec("UPDATE users SET is_admin = 1 WHERE email = ?", email); err != nil {
			return User{}, "", err
		}
	}
	u, err := s.AuthUser(raw)
	return u, raw, err
}
