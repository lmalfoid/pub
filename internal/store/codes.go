package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// Reader codes let a reader carry their identity to a new cookie. A code is
// 12 Crockford base32 characters (60 bits) from crypto/rand, shown once and
// stored only as a hash. One code per reader: a new one replaces the old.
const codeSchema = `
CREATE TABLE IF NOT EXISTS codes (
	hash       TEXT    PRIMARY KEY,        -- sha256 of the normalised code
	reader     TEXT    NOT NULL UNIQUE,    -- store.Reader key it restores
	created_at INTEGER NOT NULL
);
`

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NormCode uppercases a typed code, drops separators and maps the letters
// Crockford base32 leaves out (I L → 1, O → 0). "" if it can't be a code.
func NormCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch {
		case r == 'I' || r == 'L':
			r = '1'
		case r == 'O':
			r = '0'
		case r == '-' || r == ' ':
			continue
		}
		if !strings.ContainsRune(crockford, r) {
			return ""
		}
		b.WriteRune(r)
	}
	if b.Len() != 12 {
		return ""
	}
	return b.String()
}

func codeHash(norm string) string {
	h := sha256.Sum256([]byte("code " + norm))
	return hex.EncodeToString(h[:])
}

// NewCode makes a code for reader, replacing any earlier one. It returns the
// code grouped for reading, e.g. "K7QM-2XPA-9HFR".
func (s *Store) NewCode(reader string) (string, error) {
	var raw [12]byte
	rand.Read(raw[:])
	c := make([]byte, 12)
	for i, v := range raw {
		c[i] = crockford[v&31]
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM codes WHERE reader = ?`, reader); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`INSERT INTO codes (hash, reader, created_at) VALUES (?, ?, ?)`,
		codeHash(string(c)), reader, time.Now().Unix()); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return string(c[:4]) + "-" + string(c[4:8]) + "-" + string(c[8:]), nil
}

// Redeem returns the reader a typed code belongs to.
func (s *Store) Redeem(typed string) (string, bool, error) {
	norm := NormCode(typed)
	if norm == "" {
		return "", false, nil
	}
	var reader string
	err := s.DB.QueryRow(`SELECT reader FROM codes WHERE hash = ?`, codeHash(norm)).Scan(&reader)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return reader, err == nil, err
}
