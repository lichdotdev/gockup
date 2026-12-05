// Package store keeps projects, their screens and their components (fragments)
// in a local SQLite database.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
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

// migrations bring a database up to date, in order and each once; PRAGMA
// user_version counts those applied. Append only: never edit a released one.
var migrations = []string{
	schema,
	// the hash of the content at the last import or export, to refuse an import over later work
	`ALTER TABLE projects ADD COLUMN synced_hash TEXT`,
	`CREATE TABLE assets (
		id         INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		data       BLOB NOT NULL,
		updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (project_id, name)
	)`,
	// where a screen was dragged to on the board, in dp; NULL keeps it in the automatic rows
	`ALTER TABLE screens ADD COLUMN x REAL`,
	`ALTER TABLE screens ADD COLUMN y REAL`,
	// the folder a screen or component sits in, group "Name" { … } in a file
	`ALTER TABLE screens ADD COLUMN grp TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE components ADD COLUMN grp TEXT NOT NULL DEFAULT ''`,
	// the project as it was before each change, for Undo; the newest is the highest id
	`CREATE TABLE history (
		id         INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		state      TEXT NOT NULL
	)`,
	// when the change was made, in Unix nanoseconds; Undo stops at the project's opening
	`ALTER TABLE history ADD COLUMN at INTEGER NOT NULL DEFAULT 0`,
	// which stack the state is on: 0 for Undo, 1 for Redo
	`ALTER TABLE history ADD COLUMN redo INTEGER NOT NULL DEFAULT 0`,
	// a deleted asset is hidden, its bytes kept while the history may bring it back
	`ALTER TABLE assets ADD COLUMN deleted INTEGER NOT NULL DEFAULT 0`,
	// notes on the board; where one sits is in its source
	`CREATE TABLE notes (
		id         INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		position   INTEGER NOT NULL,
		source     TEXT NOT NULL,
		grp        TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (project_id, name)
	)`,
	// the app's own choices, such as its theme
	`CREATE TABLE settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`,
	// the design system the project is drawn with; empty for the binary's first
	`ALTER TABLE projects ADD COLUMN design_system TEXT NOT NULL DEFAULT ''`,
	// the items as the user last saw them, JSON of prints by label; NULL
	// before anything was kept
	`ALTER TABLE projects ADD COLUMN seen TEXT`,
	`CREATE TABLE journeys (
		id         INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		position   INTEGER NOT NULL,
		source     TEXT NOT NULL,
		grp        TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (project_id, name)
	)`,
	`CREATE TABLE motions (
		id         INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		position   INTEGER NOT NULL,
		source     TEXT NOT NULL,
		grp        TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (project_id, name)
	)`,
}

// historyLimit is how many changes of a project Undo can take back.
const historyLimit = 100

// stack is the history column redo: what Undo or Redo brings back.
type stack int

const (
	undoStack stack = 0
	redoStack stack = 1
)

// tables maps a declaration kind to the table holding it; it is also the
// whitelist that keeps a kind from a client out of the SQL text.
var tables = map[dsl.DeclKind]string{dsl.FragmentDecl: "components", dsl.ScreenDecl: "screens", dsl.NoteDecl: "notes", dsl.JourneyDecl: "journeys", dsl.MotionDecl: "motions"}

// ErrNotFound is returned for a project or item that does not exist.
var ErrNotFound = errors.New("not found")

type DB struct {
	db *sql.DB
}

type Project struct {
	Name               string
	DesignSystem       string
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
	if err := migrate(db, migrations); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db: db}, nil
}

func migrate(db *sql.DB, migrations []string) error {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// IMMEDIATE takes the write lock up front, so two processes opening a new
	// database wait for each other instead of both migrating
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := applyMigrations(ctx, conn, migrations); err != nil {
		conn.ExecContext(ctx, "ROLLBACK")
		return err
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
}

func applyMigrations(ctx context.Context, conn *sql.Conn, migrations []string) error {
	var v int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("the database is at schema version %d, newer than this build's %d: update gockup", v, len(migrations))
	}
	for i := v; i < len(migrations); i++ {
		if _, err := conn.ExecContext(ctx, migrations[i]); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	_, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations)))
	return err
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
	rows, err := d.db.Query(`SELECT p.name, p.design_system, p.updated_at,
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
		if err := rows.Scan(&p.Name, &p.DesignSystem, &updated, &p.Screens, &p.Fragments); err != nil {
			return nil, err
		}
		p.Updated, _ = time.Parse(time.DateTime, updated)
		ps = append(ps, p)
	}
	return ps, rows.Err()
}

func (d *DB) CreateProject(name, designSystem string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("a project needs a name")
	}
	_, err := d.db.Exec("INSERT INTO projects (name, design_system, seen) VALUES (?, ?, '{}')", name, designSystem)
	if isUnique(err) {
		return fmt.Errorf("project %q already exists", name)
	}
	return err
}

// DesignSystem is the design system project is drawn with, "" for the default.
func (d *DB) DesignSystem(project string) (string, error) {
	var ds string
	err := d.db.QueryRow("SELECT design_system FROM projects WHERE name = ?", project).Scan(&ds)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("project %q: %w", project, ErrNotFound)
	}
	return ds, err
}

func (d *DB) SetDesignSystem(project, designSystem string) error {
	res, err := d.db.Exec("UPDATE projects SET design_system = ? WHERE name = ?", designSystem, project)
	return affected(res, err, fmt.Sprintf("project %q", project))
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

// Seen is the prints of the project's items as the user last saw them, by
// label; nil when none were ever kept.
func (d *DB) Seen(project string) (map[string]uint64, error) {
	var kept sql.NullString
	err := d.db.QueryRow("SELECT seen FROM projects WHERE name = ?", project).Scan(&kept)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("project %q: %w", project, ErrNotFound)
	}
	if err != nil || !kept.Valid {
		return nil, err
	}
	var seen map[string]uint64
	return seen, json.Unmarshal([]byte(kept.String), &seen)
}

func (d *DB) SetSeen(project string, seen map[string]uint64) error {
	kept, err := json.Marshal(seen)
	if err != nil {
		return err
	}
	res, err := d.db.Exec("UPDATE projects SET seen = ? WHERE name = ?", kept, project)
	return affected(res, err, fmt.Sprintf("project %q", project))
}

// Setting is the app's choice named key, "" when it made none.
func (d *DB) Setting(key string) (string, error) {
	var v string
	err := d.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetSetting keeps the app's choice named key; "" forgets it.
func (d *DB) SetSetting(key, value string) error {
	if value == "" {
		_, err := d.db.Exec("DELETE FROM settings WHERE key = ?", key)
		return err
	}
	_, err := d.db.Exec("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}

// DeleteProject removes the project with its screens and components.
func (d *DB) DeleteProject(name string) error {
	res, err := d.db.Exec("DELETE FROM projects WHERE name = ?", name)
	return affected(res, err, "project "+name)
}

// Decls returns the project's components, its screens, its notes, its
// journeys, then its motions, each in order.
func (d *DB) Decls(project string) ([]dsl.Decl, error) {
	id, err := projectID(d.db, project)
	if err != nil {
		return nil, err
	}
	return decls(d.db, id)
}

func decls(q querier, id int64) ([]dsl.Decl, error) {
	var decls []dsl.Decl
	for _, kind := range []dsl.DeclKind{dsl.FragmentDecl, dsl.ScreenDecl, dsl.NoteDecl, dsl.JourneyDecl, dsl.MotionDecl} {
		rows, err := q.Query("SELECT name, source, grp FROM "+tables[kind]+" WHERE project_id = ? ORDER BY position", id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			dc := dsl.Decl{Kind: kind}
			if err := rows.Scan(&dc.Name, &dc.Text, &dc.Group); err != nil {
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
			// an overwrite keeps the item's group: SetGroup moves it
			res, err = tx.Exec(`INSERT INTO `+table+` (project_id, name, position, source, grp)
				VALUES (?1, ?2, (SELECT coalesce(max(position), -1) + 1 FROM `+table+` WHERE project_id = ?1), ?3, ?4)
				ON CONFLICT (project_id, name) DO UPDATE SET source = excluded.source, updated_at = CURRENT_TIMESTAMP`,
				id, dc.Name, dc.Text, dc.Group)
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

// Duplicate stores dc, a copy of the item named of, right after it and in its
// group, the screen copy at place if not nil: one change for Undo.
func (d *DB) Duplicate(project, of string, dc dsl.Decl, place *[2]float32) error {
	table, err := table(dc.Kind)
	if err != nil {
		return err
	}
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		var pos int
		var grp string
		err := tx.QueryRow("SELECT position, grp FROM "+table+" WHERE project_id = ? AND name = ?", id, of).Scan(&pos, &grp)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%s %s: %w", dc.Kind, of, ErrNotFound)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO `+table+` (project_id, name, position, source, grp)
			VALUES (?1, ?2, (SELECT coalesce(max(position), -1) + 1 FROM `+table+` WHERE project_id = ?1), ?3, ?4)`,
			id, dc.Name, dc.Text, grp)
		if isUnique(err) {
			return fmt.Errorf("%s already exists", dc.Label())
		}
		if err != nil {
			return err
		}
		var before int
		if err := tx.QueryRow("SELECT count(*) FROM "+table+" WHERE project_id = ? AND position < ?", id, pos).Scan(&before); err != nil {
			return err
		}
		if err := move(tx, table, id, dc.Kind, dc.Name, before+1); err != nil {
			return err
		}
		if place != nil {
			_, err = tx.Exec("UPDATE screens SET x = ?, y = ? WHERE project_id = ? AND name = ?", place[0], place[1], id, dc.Name)
		}
		return err
	})
}

// SetGroup puts an item in a group; "" takes it out of any.
func (d *DB) SetGroup(project string, kind dsl.DeclKind, name, group string) error {
	table, err := table(kind)
	if err != nil {
		return err
	}
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		res, err := tx.Exec("UPDATE "+table+" SET grp = ?, updated_at = CURRENT_TIMESTAMP WHERE project_id = ? AND name = ?", strings.TrimSpace(group), id, name)
		return affected(res, err, string(kind)+" "+name)
	})
}

// DeleteScreen deletes a screen with the notes pinned to it, one change for Undo.
func (d *DB) DeleteScreen(project, screen string, notes []string) error {
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		res, err := tx.Exec("DELETE FROM screens WHERE project_id = ? AND name = ?", id, screen)
		if err := affected(res, err, "screen "+screen); err != nil {
			return err
		}
		for _, n := range notes {
			if _, err := tx.Exec("DELETE FROM notes WHERE project_id = ? AND name = ?", id, n); err != nil {
				return err
			}
		}
		return nil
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
		return move(tx, table, id, kind, name, to)
	})
}

// MoveInto puts the item in group at position to among its kind, as Move
// does: one change for Undo.
func (d *DB) MoveInto(project string, kind dsl.DeclKind, name, group string, to int) error {
	table, err := table(kind)
	if err != nil {
		return err
	}
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		if _, err := tx.Exec("UPDATE "+table+" SET grp = ?, updated_at = CURRENT_TIMESTAMP WHERE project_id = ? AND name = ?", strings.TrimSpace(group), id, name); err != nil {
			return err
		}
		return move(tx, table, id, kind, name, to)
	})
}

func move(tx *sql.Tx, table string, id int64, kind dsl.DeclKind, name string, to int) error {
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
}

// ErrChanged refuses an import over a project changed since its last import or export.
var ErrChanged = errors.New("changed since its last import or export")

// Replace makes decls the whole content of the project, creating it if needed:
// the import of a file over a project, whatever the project holds.
func (d *DB) Replace(project string, decls []dsl.Decl, assets map[string][]byte) error {
	return d.replace(project, decls, assets, false)
}

// ReplaceUnchanged is Replace refusing with ErrChanged when the project has
// work its last import or export did not see.
func (d *DB) ReplaceUnchanged(project string, decls []dsl.Decl, assets map[string][]byte) error {
	return d.replace(project, decls, assets, true)
}

// MarkSynced records decls and assets as the project's content at an export.
func (d *DB) MarkSynced(project string, decls []dsl.Decl, assets map[string][]byte) error {
	res, err := d.db.Exec("UPDATE projects SET synced_hash = ? WHERE name = ?", hash(decls, assets), project)
	return affected(res, err, "project "+project)
}

func (d *DB) replace(project string, next []dsl.Decl, nextAssets map[string][]byte, unchangedOnly bool) error {
	for name, data := range nextAssets {
		if err := checkAsset(name, data); err != nil {
			return err
		}
	}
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
	if unchangedOnly {
		if err := checkUnchanged(tx, id, project, next, nextAssets); err != nil {
			return err
		}
	}
	before, err := state(tx, id)
	if err != nil {
		return err
	}
	if _, err := hideAssets(tx, "project_id = ? AND deleted = 0", id); err != nil {
		return err
	}
	for _, table := range tables {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE project_id = ?", id); err != nil {
			return err
		}
	}
	for name, data := range nextAssets {
		if _, err := tx.Exec("INSERT INTO assets (project_id, name, data) VALUES (?, ?, ?)", id, name, data); err != nil {
			return err
		}
	}
	if err := insertDecls(tx, id, next); err != nil {
		return err
	}
	if err := record(tx, id, before); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE projects SET updated_at = CURRENT_TIMESTAMP, synced_hash = ? WHERE id = ?", hash(next, nextAssets), id); err != nil {
		return err
	}
	return tx.Commit()
}

func insertDecls(tx *sql.Tx, id int64, decls []dsl.Decl) error {
	pos := map[dsl.DeclKind]int{}
	for _, dc := range decls {
		table, err := table(dc.Kind)
		if err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO "+table+" (project_id, name, position, source, grp) VALUES (?, ?, ?, ?, ?)", id, dc.Name, pos[dc.Kind], dc.Text, dc.Group)
		if isUnique(err) {
			return fmt.Errorf("%s appears twice", dc.Label())
		}
		if err != nil {
			return err
		}
		pos[dc.Kind]++
	}
	return nil
}

// projectState is what Undo brings back: the items and where the screens sit
// on the board. Assets are left out, a snapshot of them would weigh megabytes.
type projectState struct {
	Decls  []dsl.Decl
	Places map[string][2]float32
	// Assets names the assets by their row, which a rename keeps: Undo puts
	// the names back without a copy of the bytes. nil in states saved before.
	Assets map[string]int64
}

func state(q querier, id int64) (string, error) {
	var st projectState
	var err error
	if st.Decls, err = decls(q, id); err != nil {
		return "", err
	}
	if st.Places, err = places(q, id); err != nil {
		return "", err
	}
	if st.Assets, err = assetRows(q, id); err != nil {
		return "", err
	}
	b, err := json.Marshal(st)
	return string(b), err
}

// record keeps before as the state Undo returns to, unless the change left
// the project as it was; a change drops what Redo could bring back.
func record(tx *sql.Tx, id int64, before string) error {
	after, err := state(tx, id)
	if err != nil || after == before {
		return err
	}
	if _, err := tx.Exec("DELETE FROM history WHERE project_id = ? AND redo = ?", id, redoStack); err != nil {
		return err
	}
	return push(tx, id, undoStack, before)
}

// push puts a state on top of a stack and forgets what is past historyLimit.
func push(tx *sql.Tx, id int64, on stack, st string) error {
	if _, err := tx.Exec("INSERT INTO history (project_id, state, at, redo) VALUES (?, ?, ?, ?)", id, st, time.Now().UnixNano(), on); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM history WHERE project_id = ?1 AND redo = ?2 AND id <= (
		SELECT id FROM history WHERE project_id = ?1 AND redo = ?2 ORDER BY id DESC LIMIT 1 OFFSET ?3)`, id, on, historyLimit); err != nil {
		return err
	}
	// a deleted asset no state of the history names is gone for good; a state
	// names it as "name":row in its Assets
	_, err := tx.Exec(`DELETE FROM assets WHERE project_id = ?1 AND deleted = 1 AND NOT EXISTS (
		SELECT 1 FROM history h WHERE h.project_id = ?1 AND (h.state LIKE '%":' || assets.id || ',%' OR h.state LIKE '%":' || assets.id || '}%'))`, id)
	return err
}

// Undo puts the project back as it was before its last change, whether the app
// or the MCP server made it, as long as it was made after since (when the
// project was opened, as Figma does); ErrNotFound when there is none left.
func (d *DB) Undo(project string, since time.Time) error {
	return d.travel(project, since, undoStack, redoStack)
}

// LastChange is the newest change Undo would take back, an id that only
// grows; 0 when there is none.
func (d *DB) LastChange(project string) (int64, error) {
	id, err := projectID(d.db, project)
	if err != nil {
		return 0, err
	}
	var last int64
	err = d.db.QueryRow("SELECT coalesce(max(id), 0) FROM history WHERE project_id = ? AND redo = ?", id, undoStack).Scan(&last)
	return last, err
}

// Redo brings back what the last Undo took away; ErrNotFound when there is
// nothing undone, or a change was made since.
func (d *DB) Redo(project string, since time.Time) error {
	return d.travel(project, since, redoStack, undoStack)
}

// travel restores the newest state of from made after since, and keeps the
// project as it was on to, so the other one of Undo and Redo takes it back.
func (d *DB) travel(project string, since time.Time, from, to stack) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := projectID(tx, project)
	if err != nil {
		return err
	}
	var last int64
	var saved string
	err = tx.QueryRow("SELECT id, state FROM history WHERE project_id = ? AND redo = ? AND at >= ? ORDER BY id DESC LIMIT 1",
		id, from, since.UnixNano()).Scan(&last, &saved)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("project %q has nothing to bring back: %w", project, ErrNotFound)
	}
	if err != nil {
		return err
	}
	cur, err := state(tx, id)
	if err != nil {
		return err
	}
	if err := push(tx, id, to, cur); err != nil {
		return err
	}
	var st projectState
	if err := json.Unmarshal([]byte(saved), &st); err != nil {
		return err
	}
	// every row is written again: the screens this leaves as they are keep
	// the date they were edited
	if _, err := tx.Exec(`CREATE TEMP TABLE edited AS SELECT name, source, grp, updated_at FROM screens WHERE project_id = ?`, id); err != nil {
		return err
	}
	for _, table := range tables {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE project_id = ?", id); err != nil {
			return err
		}
	}
	if err := insertDecls(tx, id, st.Decls); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE screens SET updated_at = e.updated_at FROM edited e
		WHERE project_id = ? AND screens.name = e.name AND screens.source = e.source AND screens.grp = e.grp`, id); err != nil {
		return err
	}
	if _, err := tx.Exec("DROP TABLE temp.edited"); err != nil {
		return err
	}
	if st.Assets != nil {
		if err := restoreAssets(tx, id, st.Assets); err != nil {
			return err
		}
	}
	for name, p := range st.Places {
		if _, err := tx.Exec("UPDATE screens SET x = ?, y = ? WHERE project_id = ? AND name = ?", p[0], p[1], id, name); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM history WHERE id = ?", last); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE projects SET updated_at = CURRENT_TIMESTAMP WHERE id = ?", id); err != nil {
		return err
	}
	return tx.Commit()
}

// checkUnchanged passes an empty project, one whose content is the last
// synced one, and one that already holds next.
func checkUnchanged(tx *sql.Tx, id int64, project string, next []dsl.Decl, nextAssets map[string][]byte) error {
	cur, err := decls(tx, id)
	if err != nil {
		return err
	}
	curAssets, err := assets(tx, id)
	if err != nil {
		return err
	}
	var synced sql.NullString
	if err := tx.QueryRow("SELECT synced_hash FROM projects WHERE id = ?", id).Scan(&synced); err != nil {
		return err
	}
	h := hash(cur, curAssets)
	if len(cur)+len(curAssets) == 0 || h == synced.String || h == hash(next, nextAssets) {
		return nil
	}
	return fmt.Errorf("project %q: %w", project, ErrChanged)
}

func hash(decls []dsl.Decl, assets map[string][]byte) string {
	h := sha256.New()
	h.Write([]byte(dsl.JoinDecls(decls)))
	for _, name := range slices.Sorted(maps.Keys(assets)) {
		fmt.Fprintf(h, "\x00%s\x00%x", name, sha256.Sum256(assets[name]))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// MaxAssetSize bounds one asset, an icon or an image in a mockup.
const MaxAssetSize = 5 << 20

// AssetExts are the asset kinds a mockup can draw.
var AssetExts = []string{".svg", ".png"}

// checkAsset keeps an asset's name a plain file name, so an export cannot
// write outside its assets folder.
func checkAsset(name string, data []byte) error {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return fmt.Errorf("asset name %q must be a plain file name", name)
	}
	if !slices.Contains(AssetExts, strings.ToLower(filepath.Ext(name))) {
		return fmt.Errorf("asset %q must be one of %s", name, strings.Join(AssetExts, ", "))
	}
	if len(data) > MaxAssetSize {
		return fmt.Errorf("asset %q is %d bytes, over the %d limit", name, len(data), MaxAssetSize)
	}
	return nil
}

// ScreensEdited returns when each of the project's screens last changed.
func (d *DB) ScreensEdited(project string) (map[string]time.Time, error) {
	id, err := projectID(d.db, project)
	if err != nil {
		return nil, err
	}
	rows, err := d.db.Query("SELECT name, updated_at FROM screens WHERE project_id = ?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	edited := map[string]time.Time{}
	for rows.Next() {
		var name, at string
		if err := rows.Scan(&name, &at); err != nil {
			return nil, err
		}
		edited[name], _ = time.Parse(time.DateTime, at)
	}
	return edited, rows.Err()
}

// Places returns where the project's screens were dragged to on the board,
// in dp; a screen never dragged is not there.
func (d *DB) Places(project string) (map[string][2]float32, error) {
	id, err := projectID(d.db, project)
	if err != nil {
		return nil, err
	}
	return places(d.db, id)
}

func places(q querier, id int64) (map[string][2]float32, error) {
	rows, err := q.Query("SELECT name, x, y FROM screens WHERE project_id = ? AND x IS NOT NULL", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	places := map[string][2]float32{}
	for rows.Next() {
		var name string
		var p [2]float32
		if err := rows.Scan(&name, &p[0], &p[1]); err != nil {
			return nil, err
		}
		places[name] = p
	}
	return places, rows.Err()
}

// Place records where a screen was dragged to on the board, in dp.
func (d *DB) Place(project, screen string, x, y float32) error {
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		res, err := tx.Exec("UPDATE screens SET x = ?, y = ? WHERE project_id = ? AND name = ?", x, y, id, screen)
		return affected(res, err, "screen "+screen)
	})
}

// Arrange places many screens at once, one change for Undo: the board's tidy up.
func (d *DB) Arrange(project string, places map[string][2]float32) error {
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		for _, name := range slices.Sorted(maps.Keys(places)) {
			p := places[name]
			res, err := tx.Exec("UPDATE screens SET x = ?, y = ? WHERE project_id = ? AND name = ?", p[0], p[1], id, name)
			if err := affected(res, err, "screen "+name); err != nil {
				return err
			}
		}
		return nil
	})
}

// AssetKind is an asset to Rename; assets are not declarations.
const AssetKind dsl.DeclKind = "asset"

// Rename renames an item of kind (an asset with AssetKind) and writes next's
// sources over the items using it, one change for Undo.
func (d *DB) Rename(project string, kind dsl.DeclKind, old, name string, next []dsl.Decl) error {
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		var res sql.Result
		var err error
		if kind == AssetKind {
			if err := checkAsset(name, nil); err != nil {
				return err
			}
			res, err = tx.Exec("UPDATE assets SET name = ?, updated_at = CURRENT_TIMESTAMP WHERE project_id = ? AND name = ? AND deleted = 0", name, id, old)
		} else {
			table, terr := table(kind)
			if terr != nil {
				return terr
			}
			res, err = tx.Exec("UPDATE "+table+" SET name = ?, updated_at = CURRENT_TIMESTAMP WHERE project_id = ? AND name = ?", name, id, old)
		}
		if isUnique(err) {
			return fmt.Errorf("%q already exists", name)
		}
		if err := affected(res, err, string(kind)+" "+old); err != nil {
			return err
		}
		for _, dc := range next {
			table, err := table(dc.Kind)
			if err != nil {
				return err
			}
			if _, err := tx.Exec("UPDATE "+table+" SET source = ?, updated_at = CURRENT_TIMESTAMP WHERE project_id = ? AND name = ? AND source <> ?",
				dc.Text, id, dc.Name, dc.Text); err != nil {
				return err
			}
		}
		return nil
	})
}

func assetRows(q querier, id int64) (map[string]int64, error) {
	rows, err := q.Query("SELECT name, id FROM assets WHERE project_id = ? AND deleted = 0", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]int64{}
	for rows.Next() {
		var name string
		var row int64
		if err := rows.Scan(&name, &row); err != nil {
			return nil, err
		}
		m[name] = row
	}
	return m, rows.Err()
}

// restoreAssets brings the asset rows back to saved: the rows it names shown
// again under their names, deleted ones included, and the others hidden.
func restoreAssets(tx *sql.Tx, id int64, saved map[string]int64) error {
	cur, err := assetRows(tx, id)
	if err != nil {
		return err
	}
	keep := map[int64]bool{}
	for _, row := range saved {
		keep[row] = true
	}
	for _, row := range cur {
		if !keep[row] {
			if _, err := hideAssets(tx, "id = ?", row); err != nil {
				return err
			}
		}
	}
	for name, row := range saved {
		if _, err := tx.Exec("UPDATE assets SET name = ?, deleted = 0 WHERE id = ? AND project_id = ? AND (deleted <> 0 OR name <> ?)", name, row, id, name); err != nil {
			return err
		}
	}
	return nil
}

// hideAssets deletes the assets where says, keeping their rows for Undo; the
// name moves aside (it cannot hold a NUL) so a new asset can take it.
func hideAssets(tx *sql.Tx, where string, args ...any) (sql.Result, error) {
	return tx.Exec("UPDATE assets SET deleted = 1, name = name || char(0) || id, updated_at = CURRENT_TIMESTAMP WHERE "+where, args...)
}

// Assets returns the project's assets by name.
func (d *DB) Assets(project string) (map[string][]byte, error) {
	id, err := projectID(d.db, project)
	if err != nil {
		return nil, err
	}
	return assets(d.db, id)
}

func assets(q querier, id int64) (map[string][]byte, error) {
	rows, err := q.Query("SELECT name, data FROM assets WHERE project_id = ? AND deleted = 0", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string][]byte{}
	for rows.Next() {
		var name string
		var data []byte
		if err := rows.Scan(&name, &data); err != nil {
			return nil, err
		}
		m[name] = data
	}
	return m, rows.Err()
}

// PutAsset creates or replaces an asset of the project.
func (d *DB) PutAsset(project, name string, data []byte) error {
	if err := checkAsset(name, data); err != nil {
		return err
	}
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		_, err := tx.Exec(`INSERT INTO assets (project_id, name, data) VALUES (?, ?, ?)
			ON CONFLICT (project_id, name) DO UPDATE SET data = excluded.data, updated_at = CURRENT_TIMESTAMP`, id, name, data)
		return err
	})
}

func (d *DB) DeleteAsset(project, name string) error {
	return d.tx(project, func(tx *sql.Tx, id int64) error {
		res, err := hideAssets(tx, "project_id = ? AND name = ? AND deleted = 0", id, name)
		return affected(res, err, "asset "+name)
	})
}

// tx runs fn on the project in a transaction, records the change for Undo
// and marks the project updated.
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
	before, err := state(tx, id)
	if err != nil {
		return err
	}
	if err := fn(tx, id); err != nil {
		return err
	}
	if err := record(tx, id, before); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE projects SET updated_at = CURRENT_TIMESTAMP WHERE id = ?", id); err != nil {
		return err
	}
	return tx.Commit()
}

type querier interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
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
		return "", fmt.Errorf("kind must be %q, %q, %q, %q or %q, got %q", dsl.ScreenDecl, dsl.FragmentDecl, dsl.NoteDecl, dsl.JourneyDecl, dsl.MotionDecl, kind)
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
