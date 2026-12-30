package cli

import (
	"flag"
	"fmt"

	appconfig "punnet/internal/config"
	"punnet/internal/recipe"
)

func cmdServe(cfg config, args []string, version string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: punnet serve")
	}
	return runServe(cfg, version)
}

func cmdManagedPlist(cfg config, args []string) error {
	fs := flag.NewFlagSet("managed-plist", flag.ContinueOnError)
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	if fs.NArg() > 1 {
		return fmt.Errorf("usage: punnet managed-plist [PATH]")
	}
	path := "-"
	if fs.NArg() == 1 {
		path = fs.Arg(0)
	}
	products, err := recipe.ProductsFromLibrary(cfg.library, cfg.home)
	if err != nil {
		return err
	}
	return appconfig.WriteManagedPlistWithProducts(cfg.app, products, path)
}
