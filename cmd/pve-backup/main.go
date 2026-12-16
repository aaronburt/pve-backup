package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/aaronburt/pve-backup/internal/config"
	"github.com/aaronburt/pve-backup/internal/exitcode"
)

var version = "dev"

type options struct {
	configPath     string
	validateConfig bool
	force          bool
	weekly         bool
	initRepo       bool
	showVersion    bool
}

type environment struct {
	configOwner config.Owner
	stdout      io.Writer
	stderr      io.Writer
}

func main() {
	env := environment{configOwner: config.RootOwner, stdout: os.Stdout, stderr: os.Stderr}
	os.Exit(run(os.Args[1:], env).Int())
}

func run(args []string, env environment) exitcode.Code {
	opts, err := parseArgs(args, env.stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitcode.OK
	}
	if err != nil {
		fmt.Fprintf(env.stderr, "pve-backup: %v\n", err)
		return exitcode.Preflight
	}
	if opts.showVersion {
		fmt.Fprintf(env.stdout, "pve-backup %s\n", version)
		return exitcode.OK
	}

	if _, err := config.Load(opts.configPath, env.configOwner); err != nil {
		fmt.Fprintf(env.stderr, "pve-backup: %v\n", err)
		return exitcode.Preflight
	}
	if opts.validateConfig {
		fmt.Fprintf(env.stdout, "config OK: %s\n", opts.configPath)
		return exitcode.OK
	}
	fmt.Fprintln(env.stderr, "pve-backup: backup run not implemented yet")
	return exitcode.Unexpected
}

func parseArgs(args []string, stderr io.Writer) (options, error) {
	var opts options
	flags := flag.NewFlagSet("pve-backup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.configPath, "config", config.DefaultPath, "path to the YAML config")
	flags.BoolVar(&opts.validateConfig, "validate-config", false, "validate the config and exit")
	flags.BoolVar(&opts.force, "force", false, "bypass the guard_hours check")
	flags.BoolVar(&opts.weekly, "weekly", false, "run Sunday maintenance today")
	flags.BoolVar(&opts.initRepo, "init", false, "initialise an absent Borg repository")
	flags.BoolVar(&opts.showVersion, "version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	if flags.NArg() > 0 {
		return opts, fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	return opts, nil
}
