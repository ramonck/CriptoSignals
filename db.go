// +build ignore

package cryptosignals

import (
	"database/sql"
)

// DB is a simple wrapper around a sql.DB connected to a SQLite file.
type DB struct {
	*sql.DB
	path string
}

// NewDB opens (or creates) a SQLite file at the given path.
func NewDB(path string) (*DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// Ensure tables exist
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		symbol TEXT NOT NULL,
		ev_type INTEGER NOT NULL,
		side INTEGER NOT NULL,
		price REAL NOT NULL,
		ev_time INTEGER NOT NULL,
		reason TEXT,
		realized_pct REAL,
		exit_reason TEXT
	);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &DB{sql.DB: db, path: path}, nil
}

// SaveEvent inserts a strategy event.
func (d *DB) SaveEvent(symbol string, ev Event) error {
	_, err := d.Exec(`INSERT INTO events (symbol, ev_type, side, price, ev_time, reason, realized_pct, exit_reason)
		VALUES (?,?,?,?,?,?,?,?)`,
		symbol, ev.Type, ev.Side, ev.Price, ev.Time, ev.Reason, ev.RealizedPct, ev.ExitReason)
	return err
}

// LoadHistory returns all events for a given symbol, ordered by id.
func (d *DB) LoadHistory(symbol string) ([]Event, error) {
	rows, err := d.Query(`SELECT ev_type, side, price, ev_time, reason, realized_pct, exit_reason FROM events WHERE symbol=? ORDER BY id`, symbol)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.Type, &ev.Side, &ev.Price, &ev.Time, &ev.Reason, &ev.RealizedPct, &ev.ExitReason); err != nil {
			return nil, err
		}
		events = append(events, ev)
	}
	return events, rows.Err()
}

// Close closes the connection.
func (d *DB) Close() error {
	return d.DB.Close()
}

// Event type constants (matching those in strategy.go)
var (
	EntryT  = 0
	FlipT   = 1
	ExitT   = 2
)

// ----------------------------------------------------------------------------
