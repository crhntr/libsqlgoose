package libsqlgoose

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
)

const Dialect = goose.DialectCustom

const createTable = /* language=sqlite */ `CREATE TABLE goose_db_version (
		id INTEGER PRIMARY KEY,
		version_id INTEGER NOT NULL,
		is_applied INTEGER NOT NULL,
		tstamp INTEGER NOT NULL
)`

// Store is an alternate Goose Store implementation that scans tstamp as an INTEGER time.Unix value instead of a time.Time.
type Store struct {
	// Logger may be used for by each exported method.
	// Logs are level slog.LevelDebug.
	// When it is not set, logging is skipped.
	Logger *slog.Logger

	tableName string
}

var _ database.StoreExtender = &Store{}

func NewStore() *Store {
	return new(Store)
}

func NewStoreWithName(tableName string) *Store {
	s := NewStore()
	s.tableName = tableName
	return s
}

func (store *Store) replaceTableName(in string) string {
	name := store.Tablename()
	if name == goose.DefaultTablename {
		return in
	}
	return strings.Replace(in, goose.DefaultTablename, name, 1)
}

func (store *Store) logQuery(ctx context.Context, message, method, query string, args ...any) {
	if store.Logger != nil {
		args = slices.Insert(args, 0, any(slog.String("query", query)), any(slog.String("method", method)))
		store.Logger.DebugContext(ctx, message, args...)
	}
}

func (store *Store) wrapError(message string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s failed: %w", message, err)
}

func (store *Store) Tablename() string {
	return cmp.Or(store.tableName, goose.DefaultTablename)
}

func (store *Store) TableExists(ctx context.Context, db database.DBTxConn) (bool, error) {
	const message = "checking if table exists"
	query := store.replaceTableName( /* language=sqlite */ `SELECT name FROM sqlite_schema WHERE type='table' AND name='goose_db_version'`)
	store.logQuery(ctx, message, "TableExists", query)
	row := db.QueryRowContext(ctx, query)
	if err := row.Err(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, store.wrapError(message, err)
	}
	var name string
	if err := row.Scan(&name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, store.wrapError(message, err)
	}
	return name == store.Tablename(), nil
}

// CreateVersionTable differs from GOOS in that it uses an INTEGER for tstamp.
func (store *Store) CreateVersionTable(ctx context.Context, db database.DBTxConn) error {
	const message = "creating the migration version table"
	query := store.replaceTableName(createTable)
	store.logQuery(ctx, message, "CreateVersionTable", query)
	if _, err := db.ExecContext(ctx, query); err != nil {
		return store.wrapError(message, err)
	}
	return nil
}

func (store *Store) Insert(ctx context.Context, db database.DBTxConn, req database.InsertRequest) error {
	const message = "inserting a migration version"
	query := store.replaceTableName( /* language=sqlite */ `INSERT INTO goose_db_version (version_id, is_applied, tstamp) VALUES (?, ?, ?)`)
	store.logQuery(ctx, message, "Insert", query, slog.Int64("version", req.Version))
	u := time.Now().Unix()
	_, err := db.ExecContext(ctx, query, req.Version, true, u)
	return store.wrapError(message, err)
}

func (store *Store) Delete(ctx context.Context, db database.DBTxConn, version int64) error {
	const message = "deleting a migration version"
	query := store.replaceTableName( /* language=sqlite */ `DELETE FROM goose_db_version WHERE version_id=?`)
	store.logQuery(ctx, message, "Delete", query, slog.Int64("version", version))
	_, err := db.ExecContext(ctx, query, version)
	return store.wrapError(message, err)
}

// GetMigration differs from GOOS in that it scans an int64 (instead of time.Time) for tstamp and converts it into a
// time.Time.
func (store *Store) GetMigration(ctx context.Context, db database.DBTxConn, version int64) (*database.GetMigrationResult, error) {
	const message = "getting one migration"
	query := store.replaceTableName( /* language=sqlite */ `SELECT tstamp, is_applied FROM goose_db_version WHERE version_id=? ORDER BY tstamp DESC LIMIT 1`)
	store.logQuery(ctx, message, "GetMigration", query, slog.Int64("version", version))
	var (
		result database.GetMigrationResult
		tstamp int64
	)
	if err := db.QueryRowContext(ctx, query, version).Scan(&tstamp, &result.IsApplied); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: %d", database.ErrVersionNotFound, version)
		}
		return nil, store.wrapError(message, err)
	}
	result.Timestamp = time.Unix(tstamp, 0)
	return &result, nil
}

func (store *Store) GetLatestVersion(ctx context.Context, db database.DBTxConn) (int64, error) {
	const message = "getting the latest migration version"
	query := store.replaceTableName( /* language=sqlite */ `SELECT MAX(version_id) FROM goose_db_version`)
	store.logQuery(ctx, message, "GetLatestVersion", query)
	var versionID sql.NullInt64
	if err := db.QueryRowContext(ctx, query).Scan(&versionID); err != nil {
		return -1, store.wrapError(message, err)
	}
	if !versionID.Valid {
		return -1, store.wrapError(message, database.ErrVersionNotFound)
	}
	return versionID.Int64, nil
}

func (store *Store) ListMigrations(ctx context.Context, db database.DBTxConn) ([]*database.ListMigrationsResult, error) {
	const message = "listing all migration versions from highest id to lowest id"
	query := store.replaceTableName( /* language=sqlite */ `SELECT version_id, is_applied from goose_db_version ORDER BY id DESC`)
	store.logQuery(ctx, message, "ListMigrations", query)
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, store.wrapError(message, err)
	}
	var result []*database.ListMigrationsResult
	for rows.Next() {
		var row database.ListMigrationsResult
		if err := rows.Scan(&row.Version, &row.IsApplied); err != nil {
			return nil, store.wrapError(message, err)
		}
		result = append(result, &row)
	}
	return result, store.wrapError(message, rows.Err())
}
