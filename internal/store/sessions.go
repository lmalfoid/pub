package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

// Sessions is via's session store on the site's SQLite file, so readers keep
// their session (name, reactions, consent) across restarts and deploys.
// It implements via.VersionedSessionStore: via's writes then apply only to
// the revision they merged against.
type Sessions struct{ DB *sql.DB }

const sessionSchema = `
CREATE TABLE IF NOT EXISTS sessions (
	id      TEXT    PRIMARY KEY,           -- hash of the session ID, so a copied file holds no live IDs
	data    BLOB    NOT NULL,
	version INTEGER NOT NULL,              -- bumped on every write; a deleted row keeps it for a day
	expires INTEGER NOT NULL               -- unix seconds; Delete sets it to now
);
`

func sessionKey(id string) string {
	h := sha256.Sum256([]byte("session " + id))
	return hex.EncodeToString(h[:])
}

func (s Sessions) Load(ctx context.Context, id string) ([]byte, bool, error) {
	data, _, ok, err := s.LoadVersion(ctx, id)
	return data, ok, err
}

// LoadVersion reports an expired or deleted session as absent, version 0.
func (s Sessions) LoadVersion(ctx context.Context, id string) ([]byte, uint64, bool, error) {
	var data []byte
	var v uint64
	err := s.DB.QueryRowContext(ctx, `SELECT data, version FROM sessions WHERE id = ? AND expires > ?`,
		sessionKey(id), time.Now().Unix()).Scan(&data, &v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	return data, v, true, nil
}

func (s Sessions) Save(ctx context.Context, id string, data []byte, ttl time.Duration) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO sessions (id, data, version, expires) VALUES (?, ?, 1, ?)
		ON CONFLICT (id) DO UPDATE SET data = excluded.data, version = version + 1, expires = excluded.expires`,
		sessionKey(id), data, time.Now().Add(ttl).Unix())
	return err
}

// SaveIf writes only while the stored revision is still version; 0 means
// "nothing live stored", which an expired or deleted row also counts as.
func (s Sessions) SaveIf(ctx context.Context, id string, data []byte, ttl time.Duration, version uint64) (bool, error) {
	now := time.Now()
	var res sql.Result
	var err error
	if version == 0 {
		res, err = s.DB.ExecContext(ctx, `INSERT INTO sessions (id, data, version, expires) VALUES (?, ?, 1, ?)
			ON CONFLICT (id) DO UPDATE SET data = excluded.data, version = version + 1, expires = excluded.expires
			WHERE sessions.expires <= ?`,
			sessionKey(id), data, now.Add(ttl).Unix(), now.Unix())
	} else {
		res, err = s.DB.ExecContext(ctx, `UPDATE sessions SET data = ?, version = version + 1, expires = ?
			WHERE id = ? AND version = ? AND expires > ?`,
			data, now.Add(ttl).Unix(), sessionKey(id), version, now.Unix())
	}
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Delete keeps the row a day (Sweep drops it then), so a SaveIf still in
// flight can't match a reused version.
func (s Sessions) Delete(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET data = x'', version = version + 1, expires = ? WHERE id = ?`,
		time.Now().Unix(), sessionKey(id))
	return err
}

// Sweep removes sessions that expired more than a day ago.
func (s Sessions) Sweep() error {
	_, err := s.DB.Exec(`DELETE FROM sessions WHERE expires < ?`, time.Now().Add(-24*time.Hour).Unix())
	return err
}
