package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()

	direction := flag.String("direction", "up", "migration direction: up or down")
	migrationsPath := flag.String("path", "file://migrations", "path to migration files")
	seedFile := flag.String("seed", "", "optional path to SQL seed file to execute after up migration")
	flag.Parse()

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	// golang-migrate pgx5 driver expects pgx5:// scheme.
	migrateURL := dbURL
	if len(migrateURL) >= 11 && migrateURL[:11] == "postgres://" {
		migrateURL = "pgx5://" + migrateURL[11:]
	} else if len(migrateURL) >= 13 && migrateURL[:13] == "postgresql://" {
		migrateURL = "pgx5://" + migrateURL[13:]
	}

	m, err := migrate.New(*migrationsPath, migrateURL)
	if err != nil {
		log.Fatalf("failed to initialize migrate: %v", err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		if srcErr != nil || dbErr != nil {
			log.Printf("warning closing migrate: src=%v db=%v", srcErr, dbErr)
		}
	}()

	switch *direction {
	case "up":
		err = m.Up()
	case "down":
		err = m.Down()
	default:
		log.Fatalf("unsupported direction: %s", *direction)
	}

	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		log.Fatalf("migration %s failed: %v", *direction, err)
	}

	fmt.Printf("migration %s completed successfully\n", *direction)

	if *direction == "up" && *seedFile != "" {
		seedSQL, err := os.ReadFile(*seedFile)
		if err != nil {
			log.Fatalf("failed to read seed file %s: %v", *seedFile, err)
		}
		conn, err := pgx.Connect(context.Background(), dbURL)
		if err != nil {
			log.Fatalf("failed to connect for seeding: %v", err)
		}
		defer conn.Close(context.Background())

		if _, err := conn.Exec(context.Background(), string(seedSQL)); err != nil {
			log.Fatalf("failed to execute seed SQL: %v", err)
		}
		fmt.Printf("seed %s completed successfully\n", *seedFile)
	}
}
