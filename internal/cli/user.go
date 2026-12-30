package cli

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strings"

	"punnet/internal/auth"
)

func cmdUser(cfg config, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		return fmt.Errorf("usage: punnet user add [USERNAME] [--password PASS] [--role admin|readonly]")
	}
	switch args[0] {
	case "add":
		return cmdUserAdd(cfg, args[1:])
	default:
		return fmt.Errorf("usage: punnet user add [USERNAME] [--password PASS] [--role admin|readonly]")
	}
}

func cmdUserAdd(cfg config, args []string) error {
	fs := flag.NewFlagSet("user add", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	username := fs.String("username", "", "account name")
	password := fs.String("password", "", "account password")
	role := fs.String("role", auth.RoleAdmin, "admin or readonly")
	help, err := parseFlags(fs, reorderFlags(args))
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	name := strings.TrimSpace(*username)
	if fs.NArg() > 1 {
		return fmt.Errorf("usage: punnet user add [USERNAME] [--password PASS] [--role admin|readonly]")
	}
	if fs.NArg() == 1 {
		if name != "" && name != fs.Arg(0) {
			return fmt.Errorf("username given twice")
		}
		name = fs.Arg(0)
	}
	if name == "" {
		name = "admin"
	}
	if !auth.ValidRole(*role) {
		return fmt.Errorf("role must be admin or readonly")
	}
	pass := *password
	if pass == "" {
		pass, err = readUserPassword()
		if err != nil {
			return err
		}
	}
	if pass == "" {
		return fmt.Errorf("password is required")
	}
	users, err := auth.LoadUsers(cfg.home)
	if err != nil {
		return err
	}
	if _, exists := users.Get(name); exists {
		return fmt.Errorf("user %s already exists", name)
	}
	hash, err := auth.HashPassword(pass)
	if err != nil {
		return err
	}
	users.Upsert(auth.User{Username: name, PasswordHash: hash, Role: *role})
	if err := users.Save(cfg.home); err != nil {
		return err
	}
	fmt.Printf("created %s %s\n", *role, name)
	return nil
}

func readUserPassword() (string, error) {
	if stdinIsTerminal() {
		fmt.Fprint(os.Stderr, "Password: ")
	}
	in := bufio.NewReader(os.Stdin)
	pass, err := in.ReadString('\n')
	if err != nil && len(pass) == 0 {
		return "", fmt.Errorf("password is required")
	}
	return strings.TrimSpace(pass), nil
}
