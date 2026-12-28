package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	authapi "contracts/api"

	"github.com/jackc/pgx/v5/pgxpool"
)

const minPasswordLength = 12

// user creates test users (H1-12): gps user create --email E --org O --role R
// reads the password from stdin so it never appears in argv, the environment or logs.
type userSpec struct {
	email, org, role, name string
}

func parseUserArgs(args []string, name string) (userSpec, error) {
	fs := flag.NewFlagSet("user create", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	email := fs.String("email", "", "account email")
	org := fs.String("org", "", "organization name")
	role := fs.String("role", "", "admin, operator, reader or support")
	display := fs.String("name", "", "display name (defaults to the email)")
	if len(args) < 3 || args[2] != "create" {
		return userSpec{}, errors.New("usage: gps user create --email E --org O --role R [--name N] (password on stdin)")
	}
	if err := fs.Parse(args[3:]); err != nil {
		return userSpec{}, fmt.Errorf("usage: gps user create --email E --org O --role R [--name N] <<< password: %w", err)
	}
	s := userSpec{email: strings.ToLower(strings.TrimSpace(*email)), org: *org, role: *role, name: strings.TrimSpace(*display)}
	if strings.Count(s.email, "@") != 1 || strings.HasPrefix(s.email, "@") || strings.HasSuffix(s.email, "@") {
		return userSpec{}, errors.New("invalid email")
	}
	switch s.role {
	case "admin", "operator", "reader", "support":
	default:
		return userSpec{}, fmt.Errorf("invalid role %q", s.role)
	}
	if s.org == "" {
		return userSpec{}, errors.New("an organization is required")
	}
	if s.name == "" {
		s.name = s.email
	}
	return s, nil
}

func readPassword(in io.Reader) (string, error) {
	password, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(password, "\r\n"), nil
}

func insertUser(ctx context.Context, pool *pgxpool.Pool, spec userSpec, hash string) (int64, error) {
	var orgID int64
	if err := pool.QueryRow(ctx, `select id from security.org where name = $1`, spec.org).Scan(&orgID); err != nil {
		return 0, fmt.Errorf("organization %q: %w", spec.org, err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	if err := tx.QueryRow(ctx, `insert into security.app_user(name, email, pass_hash) values ($1, $2, $3) returning id`, spec.name, spec.email, hash).Scan(&id); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `insert into security.membership(user_id, org_id, role) values ($1, $2, $3)`, id, orgID, spec.role); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

// user creates test users (H1-12): gps user create --email E --org O --role R
// reads the password from stdin so it never appears in argv, the environment or logs.
func user(lookup func(string) (string, bool), stdout, _ io.Writer) error {
	dsn, _ := lookup("GPS_DB_MIGRATE")
	spec, err := parseUserArgs(os.Args, "user")
	if err != nil {
		return err
	}
	password, err := readPassword(os.Stdin)
	if err != nil {
		return err
	}
	if len(password) < minPasswordLength {
		return fmt.Errorf("password must be at least %d characters", minPasswordLength)
	}
	hash, err := authapi.HashPassword(password)
	if err != nil {
		return err
	}
	pool, err := openPool(dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id, err := insertUser(ctx, pool, spec, hash)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "user id=%d email=%s org=%s role=%s\n", id, spec.email, spec.org, spec.role)
	return nil
}
