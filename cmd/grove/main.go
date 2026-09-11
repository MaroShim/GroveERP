package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"grove/internal/db"
)

const (
	defaultPostgresDSN = "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable"
	defaultMariaDBDSN  = "grove:grovepassword@tcp(localhost:3306)/grove_db?parseTime=true"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "db":
		handleDBCli(os.Args[2:])
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("Grove CLI - Cloud-Native Hybrid Microservice Platform")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  grove <command> [subcommand] [flags]")
	fmt.Println()
	fmt.Println("Available Commands:")
	fmt.Println("  db migrate    Run database schema migrations")
	fmt.Println("  help          Show help information")
}

func handleDBCli(args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: grove db <subcommand> [flags]")
		fmt.Println("Subcommands: migrate")
		os.Exit(1)
	}

	switch args[0] {
	case "migrate":
		migrateCmd := flag.NewFlagSet("migrate", flag.ExitOnError)
		driverFlag := migrateCmd.String("driver", "postgres", "Database driver (postgres | mariadb)")
		dsnFlag := migrateCmd.String("dsn", "", "Database DSN (optional, defaults to local dev container)")
		actionFlag := migrateCmd.String("cmd", "up", "Goose action (up, down, status, reset, redo, version)")
		timeoutFlag := migrateCmd.Duration("timeout", 30*time.Second, "Migration timeout duration")

		_ = migrateCmd.Parse(args[1:])

		driver := strings.ToLower(strings.TrimSpace(*driverFlag))
		dsn := *dsnFlag
		if dsn == "" {
			switch driver {
			case db.DriverPostgres:
				dsn = defaultPostgresDSN
			case db.DriverMariaDB, db.DriverMySQL:
				dsn = defaultMariaDBDSN
			default:
				fmt.Fprintf(os.Stderr, "Error: unsupported driver %q\n", driver)
				os.Exit(1)
			}
		}

		ctx, cancel := context.WithTimeout(context.Background(), *timeoutFlag)
		defer cancel()

		fmt.Printf("[Grove DB] Running migration for driver=%s action=%s...\n", driver, *actionFlag)
		cfg := db.MigrationConfig{
			Driver:  driver,
			DSN:     dsn,
			Command: *actionFlag,
		}

		if err := db.Run(ctx, cfg); err != nil {
			fmt.Fprintf(os.Stderr, "[Grove DB] Migration failed: %v\n", err)
			os.Exit(1)
		}

		fmt.Println("[Grove DB] Migration completed successfully.")
	default:
		fmt.Fprintf(os.Stderr, "Unknown db subcommand: %s\n", args[0])
		os.Exit(1)
	}
}
