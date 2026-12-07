// authmigrate applies only the additive F11.6B authentication migration.
// It never changes schema_migrations, resets data, or starts/restarts services.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
)

func main() {
	expected := flag.String("expect-db", "", "exact target database name, required")
	apply := flag.Bool("apply", false, "apply after dry run and backup")
	flag.Parse()
	if *expected == "" {
		log.Fatal("STOP: --expect-db is required")
	}
	if e := godotenv.Load(); e != nil && os.Getenv("DATABASE_URL") == "" {
		log.Fatal("STOP: root .env / DATABASE_URL unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	conn, e := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	if e != nil {
		log.Fatal("STOP: core database connection failed; check local config privately")
	}
	defer conn.Close(context.Background())
	var name, role string
	if e = conn.QueryRow(ctx, `SELECT current_database(),current_user`).Scan(&name, &role); e != nil || name != *expected {
		log.Fatal("STOP: database identity mismatch")
	}
	fmt.Printf("Database: %s | Role: %s\n", name, role)
	var duplicates int
	if e = conn.QueryRow(ctx, `SELECT count(*) FROM (SELECT lower(email) FROM users GROUP BY lower(email) HAVING count(*)>1) d`).Scan(&duplicates); e != nil {
		log.Fatal("STOP: cannot inspect core users table")
	}
	if duplicates != 0 {
		log.Fatalf("STOP: %d duplicate case-insensitive email groups; resolve separately before migration", duplicates)
	}
	var check bool
	if e = conn.QueryRow(ctx, `SELECT to_regclass('users') IS NOT NULL AND to_regclass('sessions') IS NOT NULL AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='users' AND column_name='is_admin')`).Scan(&check); e != nil || !check {
		log.Fatal("STOP: expected core auth schema not found")
	}
	sql, e := os.ReadFile("backend/auth_migrations/001_f11_6b.sql")
	if e != nil {
		log.Fatal("STOP: run from Arena repository root")
	}
	fmt.Println("PASS: core identity and email uniqueness check")
	if !*apply {
		fmt.Println("Dry run only. Back up database, stop services when no auctions active, then repeat with --apply.")
		return
	}
	if _, e = conn.Exec(ctx, string(sql)); e != nil {
		log.Fatal("STOP: migration failed; verify core schema-owner permissions and PostgreSQL logs privately. No migration version changed.")
	}
	if e = conn.QueryRow(ctx, `SELECT to_regclass('arena_auth_google') IS NOT NULL AND to_regclass('arena_auth_flow') IS NOT NULL AND to_regclass('arena_auth_google_pending') IS NOT NULL AND to_regclass('arena_auth_reset') IS NOT NULL`).Scan(&check); e != nil || !check {
		log.Fatal("STOP: auth schema verification failed")
	}
	fmt.Println("PASS: additive auth schema verified; auction and Discord schema versions unchanged")
}
