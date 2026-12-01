// Package store keeps projects, their screens and their components (fragments)
// in a local SQLite database.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/lichdotdev/gockup/dsl"
)

const schema = `
CREATE TABLE IF NOT EXISTS projects (
	id         INTEGER PRIMARY KEY,
	name       TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS screens (
	id         INTEGER PRIMARY KEY,
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name       TEXT NOT NULL,
	position   INTEGER NOT NULL,
	source     TEXT NOT NULL,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE (project_id, name)
);
CREATE TABLE IF NOT EXISTS components (
	id         INTEGER PRIMARY KEY,
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name       TEXT NOT NULL,
	position   INTEGER NOT NULL,
	source     TEXT NOT NULL,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE (project_id, name)
);
`

// tables maps a declaration kind to the table holding it; it is also the
// whitelist that keeps a kind from a client out of the SQL text.
var tables = map[dsl.DeclKind]string{dsl.FragmentDecl: "components", dsl.ScreenDecl: "screens"}

// ErrNotFound is returned for a project or item that does not exist.
var ErrNotFound = errors.New("not found")

type DB struct {
	db *sql.DB
}

type Project struct {
	Name               string
	Screens, Fragments int
	Updated            time.Time
}

// Open opens or creates the database at path, creating its directory.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// WAL lets the app read while the MCP server, another process, writes
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	// one connection, so Version always asks the connection that saw the last read
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db: db}, nil
}

func (d *DB) Close() error { return d.db.Close() }

// Version changes whenever another connection, another process included,
// commits a change: a cheap poll for live reload.
func (d *DB) Version() (int64, error) {
	var v int64
	err := d.db.QueryRow("PRAGMA data_version").Scan(&v)
	return v, err
}

func (d *DB) Projects() ([]Project, error) {
	rows, err := d.db.Query(`SELECT p.name, p.updated_at,
		(SELECT count(*) FROM screens WHERE project_id = p.id),
		(SELECT count(*) FROM components WHERE project_id = p.id)
		FROM projects p ORDER BY p.updated_at DESC, p.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ps []Project
	for rows.Next() {
		var p Project
		var updated string
		if err := rows.Scan(&p.Name, &updated, &p.Screens, &p.Fragments); err != nil {
			return nil, err
		}
		p.Updated, _ = time.Parse(time.DateTime, updated)
		ps = append(ps, p)
	}
	return ps, rows.Err()
}

func (d *DB) CreateProject(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("a project needs a name")
	}
	_, err := d.db.Exec("INSERT INTO projects (name) VALUES (?)", name)
	if isUnique(err) {
		return fmt.Errorf("project %q already exists", name)
	}
	return err
}

func (d *DB) RenameProject(old, name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("a project needs a name")
	}
	res, err := d.db.Exec("UPDATE projects SET name = ?, updated_at = CURRENT_TIMESTAMP WHERE name = ?", name, old)
	if isUnique(err) {
		return fmt.Errorf("project %q already exists", name)
	}
	return affected(res, err, "project "+old)
}

// DeleteProject removes the project with its screens and components.
func (d *DB) DeleteProject(name string) error {
	res, err := d.db.Exec("DELETE FROM projects WHERE name = ?", name)
	return affected(res, err, "project "+name)
}

// Decls returns the project's components then its screens, each in order.
func (d *DB) Decls(project string) ([]dsl.Decl, error) {
	id, err := projectID(d.db, project)
	if err != nil {
		return nil, err
	}
	var decls []dsl.Decl
	for _, kind := range []dsl.DeclKind{dsl.FragmentDecl, dsl.ScreenDecl} {
		rows, err := d.db.Query("SELECT name, source FROM "+tables[kind]+" WHERE project_id = ? ORDER BY position", id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			dc := dsl.Decl{Kind: kind}
			if err := rows.Scan(&dc.Name, &dc.Text); err != nil {
				rows.Close()
				return nil, err
			}
			decls = append(decls, dc)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return decls, nil
}

// Put stores dc in the project. With replaces empty it creates the item, or
// overwrites the one of the same kind and name; otherwise it overwrites the
// item named replaces, renaming it to dc.Name.
func (d *DB) Put(project, replaces string, dc dsl.Decl) error {
	table, err := table(dc.Kind)
	if err != nil {
		return err
	}
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		var res sql.Result
		if replaces == "" {
			res, err = tx.Exec(`INSERT INTO `+table+` (project_id, name, position, source)
				VALUES (?1, ?2, (SELECT coalesce(max(position), -1) + 1 FROM `+table+` WHERE project_id = ?1), ?3)
				ON CONFLICT (project_id, name) DO UPDATE SET source = excluded.source, updated_at = CURRENT_TIMESTAMP`,
				id, dc.Name, dc.Text)
		} else {
			res, err = tx.Exec("UPDATE "+table+" SET name = ?, source = ?, updated_at = CURRENT_TIMESTAMP WHERE project_id = ? AND name = ?",
				dc.Name, dc.Text, id, replaces)
		}
		if isUnique(err) {
			return fmt.Errorf("%s already exists", dc.Label())
		}
		return affected(res, err, string(dc.Kind)+" "+replaces)
	})
}

func (d *DB) Delete(project string, kind dsl.DeclKind, name string) error {
	table, err := table(kind)
	if err != nil {
		return err
	}
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		res, err := tx.Exec("DELETE FROM "+table+" WHERE project_id = ? AND name = ?", id, name)
		return affected(res, err, string(kind)+" "+name)
	})
}

// Move puts the item at position to (0 is first) among its kind, clamped to the ends.
func (d *DB) Move(project string, kind dsl.DeclKind, name string, to int) error {
	table, err := table(kind)
	if err != nil {
		return err
	}
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		rows, err := tx.Query("SELECT name FROM "+table+" WHERE project_id = ? ORDER BY position", id)
		if err != nil {
			return err
		}
		var names []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return err
			}
			names = append(names, n)
		}
		rows.Close()
		from := -1
		for i, n := range names {
			if n == name {
				from = i
			}
		}
		if from < 0 {
			return fmt.Errorf("%s %s: %w", kind, name, ErrNotFound)
		}
		names = append(names[:from], names[from+1:]...)
		to = min(max(to, 0), len(names))
		names = append(names[:to], append([]string{name}, names[to:]...)...)
		for i, n := range names {
			if _, err := tx.Exec("UPDATE "+table+" SET position = ? WHERE project_id = ? AND name = ?", i, id, n); err != nil {
				return err
			}
		}
		return nil
	})
}

// Replace makes decls the whole content of the project, creating it if needed:
// the import of a file over a project.
func (d *DB) Replace(project string, decls []dsl.Decl) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO projects (name) VALUES (?) ON CONFLICT (name) DO NOTHING", project); err != nil {
		return err
	}
	id, err := projectID(tx, project)
	if err != nil {
		return err
	}
	pos := map[dsl.DeclKind]int{}
	for kind, table := range tables {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE project_id = ?", id); err != nil {
			return err
		}
		pos[kind] = 0
	}
	for _, dc := range decls {
		table, err := table(dc.Kind)
		if err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO "+table+" (project_id, name, position, source) VALUES (?, ?, ?, ?)", id, dc.Name, pos[dc.Kind], dc.Text)
		if isUnique(err) {
			return fmt.Errorf("%s appears twice", dc.Label())
		}
		if err != nil {
			return err
		}
		pos[dc.Kind]++
	}
	if _, err := tx.Exec("UPDATE projects SET updated_at = CURRENT_TIMESTAMP WHERE id = ?", id); err != nil {
		return err
	}
	return tx.Commit()
}

// tx runs fn on the project in a transaction and marks the project updated.
func (d *DB) tx(project string, fn func(tx *sql.Tx, id int64) error) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := projectID(tx, project)
	if err != nil {
		return err
	}
	if err := fn(tx, id); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE projects SET updated_at = CURRENT_TIMESTAMP WHERE id = ?", id); err != nil {
		return err
	}
	return tx.Commit()
}

type querier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func projectID(q querier, name string) (int64, error) {
	var id int64
	err := q.QueryRow("SELECT id FROM projects WHERE name = ?", name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("project %q: %w", name, ErrNotFound)
	}
	return id, err
}

func table(kind dsl.DeclKind) (string, error) {
	t, ok := tables[kind]
	if !ok {
		return "", fmt.Errorf("kind must be %q or %q, got %q", dsl.ScreenDecl, dsl.FragmentDecl, kind)
	}
	return t, nil
}

func affected(res sql.Result, err error, what string) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return fmt.Errorf("%s: %w", what, ErrNotFound)
	}
	return nil
}

// isUnique reports a UNIQUE constraint violation; the driver's error has no
// exported code to compare without importing its internals.
func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
