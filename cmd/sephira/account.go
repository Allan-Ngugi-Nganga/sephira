package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/auth"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// runAccount bootstraps hosted accounts:
//
//	sephira account add <email> [-name "Display Name"] [-db path]   (password read from stdin)
//	sephira account list [-db path]
func runAccount(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	const use = `usage: sephira account add <email> [-name "Display Name"] [-db path] | list [-db path]`
	dbPath, name := "", ""
	rest := []string{}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-db", "--db":
			if i+1 >= len(args) {
				return fmt.Errorf("-db needs a path")
			}
			i++
			dbPath = args[i]
		case "-name", "--name":
			if i+1 >= len(args) {
				return fmt.Errorf("-name needs a value")
			}
			i++
			name = args[i]
		default:
			rest = append(rest, args[i])
		}
	}
	if len(rest) == 0 {
		return fmt.Errorf("%s", use)
	}
	path := dbPath
	if path == "" {
		var err error
		path, err = store.DefaultPath()
		if err != nil {
			return fmt.Errorf("db path: %w", err)
		}
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
	switch rest[0] {
	case "add":
		if len(rest) != 2 {
			return fmt.Errorf(`usage: sephira account add <email> [-name "Display Name"]`)
		}
		fmt.Fprint(out, "password: ")
		line, rerr := bufio.NewReader(in).ReadString('\n')
		if rerr != nil && line == "" {
			return fmt.Errorf("password must be provided on stdin")
		}
		pw := strings.TrimRight(line, "\r\n")
		if len(pw) < 8 {
			return fmt.Errorf("password must be at least 8 characters")
		}
		hash, err := auth.Hash(pw)
		if err != nil {
			return err
		}
		acct, err := st.CreateAccount(ctx, store.Account{Email: rest[1], Name: name, PasswordHash: hash})
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "\ncreated %s\t%s\t%s\n", acct.ID, acct.Email, acct.Name)
	case "list":
		if len(rest) != 1 {
			return fmt.Errorf("%s", use)
		}
		accts, err := st.ListAccounts(ctx)
		if err != nil {
			return err
		}
		if len(accts) == 0 {
			fmt.Fprintln(out, "no accounts")
			return nil
		}
		for _, a := range accts {
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", a.ID, a.Email, a.Name, a.CreatedAt)
		}
	default:
		return fmt.Errorf("unknown account command %q (want add or list)", rest[0])
	}
	return nil
}
