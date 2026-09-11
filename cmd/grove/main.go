package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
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
	case "idl":
		handleIDLCli(os.Args[2:])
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
	fmt.Println("  idl gen       Generate Kitex RPC and gRPC stubs from Protobuf SSOT")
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

func handleIDLCli(args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: grove idl <subcommand> [flags]")
		fmt.Println("Subcommands: gen")
		os.Exit(1)
	}

	switch args[0] {
	case "gen":
		idlDir := "idl/proto"
		fmt.Println("[Grove IDL] Discovering Protobuf files under", idlDir, "...")

		var protoFiles []string
		err := filepath.WalkDir(idlDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".proto") {
				protoFiles = append(protoFiles, path)
			}
			return nil
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "[Grove IDL] Failed to scan proto directory: %v\n", err)
			os.Exit(1)
		}

		if len(protoFiles) == 0 {
			fmt.Println("[Grove IDL] No .proto files found.")
			return
		}

		// Ensure bin is in PATH for protoc-gen-go plugins
		currPath := os.Getenv("PATH")
		absBin, _ := filepath.Abs("bin")
		if !strings.Contains(currPath, absBin) {
			os.Setenv("PATH", absBin+":"+currPath)
		}

		kitexBin := findExecutable("kitex", "bin/kitex")
		protocBin := findExecutable("protoc", "/opt/homebrew/bin/protoc")

		for _, pf := range protoFiles {
			fmt.Printf("[Grove IDL] Generating stubs for %s\n", pf)

			// 1. Generate Kitex RPC stubs
			cmdKitex := exec.Command(kitexBin, "-module", "grove", "-type", "protobuf", "-I", idlDir, pf)
			cmdKitex.Stdout = os.Stdout
			cmdKitex.Stderr = os.Stderr
			if err := cmdKitex.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "[Grove IDL] Kitex generation failed for %s: %v\n", pf, err)
				os.Exit(1)
			}

			// 2. Generate gRPC stubs
			cmdGrpc := exec.Command(protocBin, "--go-grpc_out=.", "--go-grpc_opt=module=grove", "-I", idlDir, pf)
			cmdGrpc.Stdout = os.Stdout
			cmdGrpc.Stderr = os.Stderr
			if err := cmdGrpc.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "[Grove IDL] gRPC generation failed for %s: %v\n", pf, err)
				os.Exit(1)
			}
		}

		fmt.Println("[Grove IDL] Protobuf SSOT code generation completed successfully.")
	default:
		fmt.Fprintf(os.Stderr, "Unknown idl subcommand: %s\n", args[0])
		os.Exit(1)
	}
}

func findExecutable(name string, localFallback string) string {
	if localFallback != "" {
		if _, err := os.Stat(localFallback); err == nil {
			abs, err := filepath.Abs(localFallback)
			if err == nil {
				return abs
			}
		}
	}
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	return name
}
