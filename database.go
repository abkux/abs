package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

var db *sql.DB

func initDB() {
	dsn := os.Getenv("DATABASE_URL")
	var err error
	db, err = sql.Open("pgx", dsn)
	if err != nil {
		log.Fatalf("Unable to parse database connection string: %v\n", err)
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(25)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err = db.PingContext(ctx); err != nil {
		log.Fatalf("Database connection failed: %v\n", err)
	}

	migrationQuery := `
    CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

    CREATE TABLE IF NOT EXISTS blobs (
            id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
            original_name TEXT NOT NULL,
            stored_name TEXT NOT NULL UNIQUE,
            mime_type TEXT NOT NULL,
            extension TEXT,
            size_bytes BIGINT NOT NULL,
            disk_path TEXT NOT NULL,
            sha256 CHAR(64),
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
            deleted_at TIMESTAMPTZ
    )`

	_, err = db.ExecContext(ctx, migrationQuery)
	if err != nil {
		log.Fatalf("Failed to run database migrations: %v\n", err)
	}

	fmt.Println("Database connection pool established successfully.")
}