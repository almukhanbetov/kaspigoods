package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"kaspigoods/internal/adminauth"
	"kaspigoods/internal/config"
)

const usersUsage = `usage (administrator accounts of the management UI):
  importer users create --login LOGIN --role admin|operator|viewer [--name NAME] [--perm P1,P2]
  importer users list
  importer users set-password --login LOGIN        new password, all sessions of the account end
  importer users set-access --login LOGIN --role ROLE [--perm P1,P2]
  importer users disable|enable --login LOGIN      disabling ends all sessions
  importer users sessions --login LOGIN
  importer users revoke-sessions --login LOGIN [--id N]
  importer users unlock --login LOGIN              forget failed login attempts
  importer users events [--login LOGIN] [--limit N]
The password is asked in the terminal and is not shown; it cannot be passed as an argument, variable or pipe.`

func usersCmd(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, args []string) error {
	if len(args) == 0 {
		fmt.Println(usersUsage)
		return errors.New("users: command required")
	}
	fs := flag.NewFlagSet("users "+args[0], flag.ContinueOnError)
	login := fs.String("login", "", "login")
	name := fs.String("name", "", "display name")
	role := fs.String("role", "", "admin|operator|viewer")
	perm := fs.String("perm", "", "extra permissions, comma separated")
	id := fs.Int64("id", 0, "session id (0 = all)")
	limit := fs.Int("limit", 50, "number of records")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 { // never accept a password by position
		return errors.New("users: unexpected arguments")
	}
	if *login == "" && args[0] != "list" && args[0] != "events" {
		return errors.New("--login required")
	}
	var perms []string
	for _, p := range strings.Split(*perm, ",") {
		if p = strings.TrimSpace(p); p != "" {
			perms = append(perms, p)
		}
	}
	s := &adminauth.Store{Pool: pool, TTL: cfg.HTTP.SessionTTL, Idle: cfg.HTTP.SessionIdle}
	actor := cliActor().ID
	done := func(err error, msg string) error {
		if err == nil {
			fmt.Println(msg)
		}
		return err
	}
	switch args[0] {
	case "create":
		if err := adminauth.CheckAccess(*role, perms); err != nil {
			return err
		}
		pw, err := askPassword(*login)
		if err != nil {
			return err
		}
		uid, err := s.CreateUser(ctx, *login, *name, *role, perms, pw, actor)
		return done(err, fmt.Sprintf("account %d %q created (role %s)", uid, adminauth.NormalizeLogin(*login), *role))
	case "set-password":
		if _, err := s.UserByLogin(ctx, *login); err != nil {
			return err
		}
		pw, err := askPassword(*login)
		if err != nil {
			return err
		}
		return done(s.SetPassword(ctx, *login, pw, actor), "password changed, all sessions of the account ended")
	case "set-access":
		return done(s.SetAccess(ctx, *login, *role, perms, actor), "role and permissions changed")
	case "disable", "enable":
		return done(s.SetActive(ctx, *login, args[0] == "enable", actor), "account "+args[0]+"d")
	case "unlock":
		return done(s.Unlock(ctx, *login, actor), "failed attempts forgotten")
	case "revoke-sessions":
		u, err := s.UserByLogin(ctx, *login)
		if err != nil {
			return err
		}
		n, err := s.RevokeSessions(ctx, u.ID, *id, 0, actor, adminauth.Origin{})
		return done(err, fmt.Sprintf("sessions ended: %d", n))
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	str := func(p *string) string {
		if p == nil {
			return "-"
		}
		return *p
	}
	switch args[0] {
	case "list":
		us, err := s.Users(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintln(w, "ID\tLOGIN\tNAME\tROLE\tEXTRA PERMISSIONS\tACTIVE\tLAST LOGIN\tSESSIONS")
		for _, u := range us {
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%v\t%s\t%d\n", u.ID, u.Login, u.Name, u.Role, strings.Join(u.Permissions, ","), u.Active, ts(u.LastLogin), u.Sessions)
		}
	case "sessions":
		u, err := s.UserByLogin(ctx, *login)
		if err != nil {
			return err
		}
		items, err := s.Sessions(ctx, u.ID, 0)
		if err != nil {
			return err
		}
		fmt.Fprintln(w, "ID\tCREATED\tLAST SEEN\tEXPIRES\tIP\tUSER AGENT")
		for _, x := range items {
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%q\n", x.ID, ts(&x.CreatedAt), ts(&x.LastSeenAt), ts(&x.ExpiresAt), str(x.IP), str(x.UserAgent))
		}
	case "events":
		items, _, err := s.Events(ctx, *login, *limit, 0)
		if err != nil {
			return err
		}
		fmt.Fprintln(w, "TIME\tEVENT\tLOGIN\tIP\tACTOR\tDETAILS")
		for _, e := range items {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%v\n", ts(&e.OccurredAt), e.Event, str(e.Login), str(e.IP), e.Actor, e.Details)
		}
	default:
		fmt.Println(usersUsage)
		return fmt.Errorf("unknown users command %q", args[0])
	}
	return w.Flush()
}

// askPassword reads a new password twice from the terminal without echo.
func askPassword(login string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("the password is entered interactively: run the command in a terminal (docker compose run -it …)")
	}
	read := func(prompt string) (string, error) {
		fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	p1, err := read("New password (at least 12 characters): ")
	if err != nil {
		return "", err
	}
	if err := adminauth.CheckPassword(adminauth.NormalizeLogin(login), p1); err != nil {
		return "", err
	}
	p2, err := read("Repeat the password: ")
	if err != nil {
		return "", err
	}
	if p1 != p2 {
		return "", errors.New("the passwords do not match")
	}
	return p1, nil
}
