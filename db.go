package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"log"
	"math/big"
	"net/url"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func initDB(connStr string) (*sql.DB, error) {
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		return nil, fmt.Errorf("error opening db connection: %w", err)
	}

	if err := db.PingContext(context.Background()); err != nil {
		return nil, fmt.Errorf("error testing db connection: %w", err)
	}

	log.Println("Successfully connected to the database.")
	return db, nil
}

// checkSchema attempts to run golang-migrate in a read-only or low-privilege capacity.
// If there are unapplied migrations, it will inherently fail due to restricted permissions.
func checkSchema(db *sql.DB) error {
	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		return fmt.Errorf("error creating db driver instance: %w", err)
	}

	m, err := migrate.NewWithDatabaseInstance(
		"file://migrations",
		"postgres", driver)
	if err != nil {
		return fmt.Errorf("error instantiating migrate: %w", err)
	}

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("schema validation failed (out of date or restricted permissions) - RUN BOOTSTRAP: %w", err)
	}

	log.Println("Database schemas completely verified.")
	return nil
}

// bootstrapDatabase triggers the high-privilege flow. It clones the postgres default struct, builds the DB, migrates it, and creates restricted roles.
func bootstrapDatabase(adminURL string) error {
	u, err := url.Parse(adminURL)
	if err != nil {
		return fmt.Errorf("invalid admin url: %w", err)
	}

	// Connect physically to the system default database 'postgres' to issue CREATE DATABASE
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName == "" {
		dbName = "bokforing"
	}
	u.Path = "/postgres"
	postgresURL := u.String()

	adminDB, err := sql.Open("pgx", postgresURL)
	if err != nil {
		return fmt.Errorf("error opening admin db: %w", err)
	}
	defer adminDB.Close()

	if err := adminDB.PingContext(context.Background()); err != nil {
		return fmt.Errorf("admin db connection refused (check ADMIN_DATABASE_URL): %w", err)
	}

	var exists bool
	err = adminDB.QueryRow("SELECT EXISTS(SELECT datname FROM pg_catalog.pg_database WHERE datname = $1)", dbName).Scan(&exists)
	if err != nil {
		return fmt.Errorf("error checking db existence: %w", err)
	}

	if !exists {
		log.Printf("Creating database %s...", dbName)
		_, err = adminDB.Exec("CREATE DATABASE " + dbName)
		if err != nil {
			return fmt.Errorf("error creating database: %w", err)
		}
	} else {
		log.Printf("Database %s already exists.", dbName)
	}

	// Connect specifically to our new database as literal Superuser to run Migrations
	u.Path = "/" + dbName
	targetAdminURL := u.String()
	db, err := sql.Open("pgx", targetAdminURL)
	if err != nil {
		return fmt.Errorf("error opening target db as admin: %w", err)
	}
	defer db.Close()

	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		return fmt.Errorf("error creating db driver instance: %w", err)
	}

	m, err := migrate.NewWithDatabaseInstance("file://migrations", "postgres", driver)
	if err != nil {
		return fmt.Errorf("error instantiating migrate: %w", err)
	}

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("error running migrations: %w", err)
	}
	log.Println("Database migrations applied successfully via Admin.")

	// Securely establish Operational Roles
	runtimeUser := dbName + "_runtime"
	runtimePassword := generatePassword(32)

	err = adminDB.QueryRow("SELECT EXISTS(SELECT rolname FROM pg_roles WHERE rolname = $1)", runtimeUser).Scan(&exists)
	if err != nil {
		return fmt.Errorf("error checking role existence: %w", err)
	}

	if !exists {
		log.Printf("Creating operational user %s...", runtimeUser)
		_, err = db.Exec(fmt.Sprintf("CREATE ROLE %s WITH LOGIN PASSWORD '%s'", runtimeUser, runtimePassword))
		if err != nil {
			return fmt.Errorf("error creating role: %w", err)
		}
	} else {
		log.Printf("User %s exists. Rotating password to newly generated secure string...", runtimeUser)
		_, err = db.Exec(fmt.Sprintf("ALTER ROLE %s WITH PASSWORD '%s'", runtimeUser, runtimePassword))
		if err != nil {
			return fmt.Errorf("error altering role password: %w", err)
		}
	}

	log.Println("Configuring strict DML (Data Manipulation) operational privileges...")
	db.Exec("REVOKE CREATE ON SCHEMA public FROM PUBLIC")
	db.Exec(fmt.Sprintf("GRANT USAGE ON SCHEMA public TO %s", runtimeUser))
	db.Exec(fmt.Sprintf("GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO %s", runtimeUser))
	db.Exec(fmt.Sprintf("ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO %s", runtimeUser))

	// Format secure string
	u.User = url.UserPassword(runtimeUser, runtimePassword)
	log.Println("\n=======================================================")
	log.Println("✨ BOOTSTRAP SUCCESSFUL. DATABASE READY & SECURED. ✨")
	log.Println("Please place this connection string securely in your .env file:")
	log.Printf("DATABASE_URL=%s", u.String())
	log.Println("=======================================================")

	return nil
}

func generatePassword(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			panic(err)
		}
		b[i] = charset[n.Int64()]
	}
	return string(b)
}
