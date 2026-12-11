package store

import "time"

// Push subscriptions: browsers that asked to hear of new chapters. The
// endpoint is the push service's URL for one browser; p256dh and auth are its
// keys (base64url), which encrypt what is sent to it.
const pushSchema = `
CREATE TABLE IF NOT EXISTS push_subs (
	endpoint TEXT PRIMARY KEY,
	p256dh   TEXT    NOT NULL,
	auth     TEXT    NOT NULL,
	reader   TEXT    NOT NULL,
	at       INTEGER NOT NULL -- unix seconds
);
`

type PushSub struct {
	Endpoint, P256dh, Auth, Reader string
}

// MaxPushSubs caps the table and each reader's rows: a client can post any
// endpoint on the allowed hosts, and each costs a request per chapter.
const (
	MaxPushSubs      = 20_000
	MaxPushPerReader = 5
)

// Subscribe stores or refreshes sub. It reports false, storing nothing, when
// the reader or the table is at its cap.
func (s *Store) Subscribe(sub PushSub, now time.Time) (bool, error) {
	var mine, all int
	if err := s.DB.QueryRow(`SELECT count(*) FILTER (WHERE reader = ?), count(*) FROM push_subs`, sub.Reader).Scan(&mine, &all); err != nil {
		return false, err
	}
	var exists bool
	if err := s.DB.QueryRow(`SELECT EXISTS (SELECT 1 FROM push_subs WHERE endpoint = ?)`, sub.Endpoint).Scan(&exists); err != nil {
		return false, err
	}
	if !exists && (mine >= MaxPushPerReader || all >= MaxPushSubs) {
		return false, nil
	}
	_, err := s.DB.Exec(`INSERT INTO push_subs (endpoint, p256dh, auth, reader, at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (endpoint) DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth, reader = excluded.reader, at = excluded.at`,
		sub.Endpoint, sub.P256dh, sub.Auth, sub.Reader, now.Unix())
	return err == nil, err
}

// Unsubscribe drops one browser. reader must match unless it is "" (the push
// service said the endpoint is gone).
func (s *Store) Unsubscribe(endpoint, reader string) error {
	_, err := s.DB.Exec(`DELETE FROM push_subs WHERE endpoint = ? AND (? = '' OR reader = ?)`, endpoint, reader, reader)
	return err
}

func (s *Store) PushSubs() ([]PushSub, error) {
	rows, err := s.DB.Query(`SELECT endpoint, p256dh, auth, reader FROM push_subs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSub
	for rows.Next() {
		var p PushSub
		if err := rows.Scan(&p.Endpoint, &p.P256dh, &p.Auth, &p.Reader); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
