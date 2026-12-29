// Package migrator aplica as migrations do diretório migrations/ com o goose.
package migrator

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"
)

const (
	// lastLegacyVersion é a última migration criada na época do golang-migrate.
	lastLegacyVersion = 78

	// baselineLockID evita que duas instâncias façam o baseline ao mesmo tempo.
	baselineLockID = 7078
)

// legacyGaps são os números até lastLegacyVersion que nunca chegaram à main.
// Não podem entrar no baseline: se uma migration com um desses números for
// mergeada depois, ela precisa ser executada, e não dada como aplicada.
var legacyGaps = map[int64]bool{71: true, 72: true, 76: true}

// Up aplica todas as migrations pendentes, inclusive as que têm versão menor
// que a última aplicada (branches mergeadas fora de ordem). Em bancos que
// vinham do golang-migrate, importa antes o histórico existente.
func Up(ctx context.Context, db *sql.DB, migrations fs.FS) ([]*goose.MigrationResult, error) {
	if err := baseline(ctx, db); err != nil {
		return nil, fmt.Errorf("baseline from golang-migrate: %w", err)
	}

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, err
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations,
		goose.WithAllowOutofOrder(true),
		goose.WithSessionLocker(locker),
	)
	if err != nil {
		return nil, err
	}

	return provider.Up(ctx)
}

// baseline registra no goose as migrations que o golang-migrate já aplicou.
// Não faz nada em banco vazio nem quando o goose já tem histórico. A tabela
// schema_migrations é mantida intacta, para permitir voltar a versão da API.
func baseline(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", baselineLockID)); err != nil {
		return err
	}

	var hasLegacy, hasGoose bool
	if err := tx.QueryRowContext(ctx,
		"SELECT to_regclass('schema_migrations') IS NOT NULL, to_regclass('goose_db_version') IS NOT NULL",
	).Scan(&hasLegacy, &hasGoose); err != nil {
		return err
	}
	if !hasLegacy || hasGoose {
		return nil
	}

	var current int64
	var dirty bool
	err = tx.QueryRowContext(ctx, "SELECT version, dirty FROM schema_migrations LIMIT 1").Scan(&current, &dirty)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if dirty {
		return fmt.Errorf("schema_migrations is dirty at version %d: fix it manually before migrating", current)
	}
	if current > lastLegacyVersion {
		return fmt.Errorf("schema_migrations is at version %d, above the last known legacy version %d: "+
			"this database has migrations from an unmerged branch", current, lastLegacyVersion)
	}

	store, err := database.NewStore(goose.DialectPostgres, goose.DefaultTablename)
	if err != nil {
		return err
	}
	if err := store.CreateVersionTable(ctx, tx); err != nil {
		return err
	}
	// A versão 0 é a linha inicial que o próprio goose grava ao criar a tabela
	for version := int64(0); version <= current; version++ {
		if legacyGaps[version] {
			continue
		}
		if err := store.Insert(ctx, tx, database.InsertRequest{Version: version}); err != nil {
			return err
		}
	}

	return tx.Commit()
}
