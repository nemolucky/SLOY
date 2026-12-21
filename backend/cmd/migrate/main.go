package main

import (
	"context"
	"fmt"
	"github.com/nemolucky/SLOY/backend/internal/config"
	"github.com/pressly/goose/v3"
	"log"
	"os"
	"regexp"
	"strings"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("missing migration command")
	}
	if err := config.Load(); err != nil {
		return err
	}
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	if args[0] == "create" {
		if len(args) != 2 || !regexp.MustCompile("^[a-z][a-z0-9_]*$").MatchString(args[1]) {
			return fmt.Errorf("use make migrate-create NAME=create_users")
		}
		files, err := os.ReadDir("migrations")
		if err != nil {
			return err
		}
		stamp := time.Now().UTC().Truncate(time.Second)
		for _, f := range files {
			prefix, _, _ := strings.Cut(f.Name(), "_")
			if t, e := time.Parse("20060102150405", prefix); e == nil && !t.Before(stamp) {
				stamp = t.Add(time.Second)
			}
		}
		path := "migrations/" + stamp.Format("20060102150405") + "_" + args[1] + ".sql"
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		_, err = f.WriteString("-- +goose Up\nSELECT 1;\n\n-- +goose Down\nSELECT 1;\n")
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			fmt.Println(path)
		}
		return err
	}
	db, err := config.Open()
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	return goose.RunContext(context.Background(), args[0], db, "migrations", args[1:]...)
}
