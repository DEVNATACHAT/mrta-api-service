package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		fmt.Fprintln(os.Stderr, "DB_URL environment variable is required")
		os.Exit(1)
	}
	migDir := os.Getenv("MIGRATIONS_DIR")
	if migDir == "" {
		migDir = "file://migrations"
	}

	cmd := "up"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	m, err := migrate.New(migDir, dbURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate init error: %v\n", err)
		os.Exit(1)
	}
	defer m.Close()

	switch cmd {
	case "up":
		err = m.Up()
	case "down":
		err = m.Down()
	case "steps":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: migrate steps <n>")
			os.Exit(1)
		}
		n, convErr := strconv.Atoi(os.Args[2])
		if convErr != nil {
			fmt.Fprintf(os.Stderr, "invalid steps: %v\n", convErr)
			os.Exit(1)
		}
		err = m.Steps(n)
	case "force":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: migrate force <version>")
			os.Exit(1)
		}
		v, convErr := strconv.Atoi(os.Args[2])
		if convErr != nil {
			fmt.Fprintf(os.Stderr, "invalid version: %v\n", convErr)
			os.Exit(1)
		}
		err = m.Force(v)
	case "status", "version":
		v, dirty, vErr := m.Version()
		if errors.Is(vErr, migrate.ErrNilVersion) {
			fmt.Println("version: none")
			return
		}
		if vErr != nil {
			fmt.Fprintf(os.Stderr, "version error: %v\n", vErr)
			os.Exit(1)
		}
		fmt.Printf("version: %d (dirty=%v)\n", v, dirty)
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q (use: up|down|steps|force|status)\n", cmd)
		os.Exit(1)
	}

	if errors.Is(err, migrate.ErrNoChange) {
		fmt.Println("migrations: no change")
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate %s error: %v\n", cmd, err)
		os.Exit(1)
	}
	fmt.Printf("migrate %s succeeded\n", cmd)
}
