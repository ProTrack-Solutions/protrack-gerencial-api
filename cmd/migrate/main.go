package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/url"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/joho/godotenv"
	"github.com/pressly/goose/v3"

	"github.com/ProTrack-Solutions/protrack-api/internal/database/migrator"
)

const migrationsDir = "migrations"

// Uso:
//
//	migrate               aplica as migrations pendentes
//	migrate create <nome> cria uma migration nova, com timestamp no nome
func main() {
	if len(os.Args) > 1 {
		if len(os.Args) != 3 || os.Args[1] != "create" {
			log.Fatal("usage: migrate [create <name>]")
		}
		if err := goose.Create(nil, migrationsDir, os.Args[2], "sql"); err != nil {
			log.Fatal(err)
		}
		return
	}

	// Carrega .env
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found")
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = buildDatabaseURL()
	}
	if databaseURL == "" {
		log.Fatal("DATABASE_URL not set and DB_* variables are incomplete")
	}

	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	results, err := migrator.Up(context.Background(), db, os.DirFS(migrationsDir))
	if err != nil {
		log.Fatal(err)
	}
	if len(results) == 0 {
		log.Println("No migrations to apply")
		return
	}
	for _, result := range results {
		log.Println(result)
	}

	log.Println("✅ Migrations applied successfully")
}

// buildDatabaseURL monta a URL a partir das mesmas variáveis DB_* usadas pela API
func buildDatabaseURL() string {
	host := os.Getenv("DB_HOST")
	user := os.Getenv("DB_USER")
	name := os.Getenv("DB_NAME")
	if host == "" || user == "" || name == "" {
		return ""
	}

	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}

	sslMode := os.Getenv("DB_SSLMODE")
	if sslMode == "" {
		sslMode = "disable"
	}

	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, os.Getenv("DB_PASSWORD")),
		Host:     fmt.Sprintf("%s:%s", host, port),
		Path:     name,
		RawQuery: url.Values{"sslmode": {sslMode}}.Encode(),
	}

	return u.String()
}
