package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/spf13/cobra"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/supervisor"
)

// The migrate / adduser / keys subcommands already exist in the api
// binary. Rather than duplicate goose wiring and the argon2id user
// bootstrap here (and risk drift), the unified binary delegates to
// `maktaba-api <sub> <args...>`, forwarding stdio so prompts and output
// pass through unchanged. DisableFlagParsing hands every flag straight
// to the child so we never have to mirror its flag set.

func newMigrateCmd() *cobra.Command {
	return delegateCmd("migrate", "Run database migrations (delegates to maktaba-api)")
}

func newAddUserCmd() *cobra.Command {
	return delegateCmd("adduser", "Seed the first admin user (delegates to maktaba-api)")
}

// newReviewHomeCmd is `maktaba-server review-home seed|rotate` (Epic 58 story 58.04): the store
// reviewers' home's accounts, run on that home (docs/stores/review-home.md).
func newReviewHomeCmd() *cobra.Command {
	return delegateCmd("review-home", "Seed the store reviewers' home or rotate its passwords (delegates to maktaba-api)")
}

func newLicenseCmd() *cobra.Command {
	return delegateCmd("license", "Apply or show the home's license (delegates to maktaba-api)")
}

func newKeysCmd() *cobra.Command {
	return delegateCmd("keys", "Generate or rotate JWT signing keys (delegates to maktaba-api)")
}

// newComponentsCmd is `maktaba-server components …` (Epic 51 story 51.08). Its exit
// codes mean something to scripts (2: a write with no terminal and no --yes, 3: the
// server is not running), so the child's code is this process's.
func newComponentsCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "components",
		Short:              "List, turn on, off, stop or start the components, import or make an offline file (delegates to maktaba-api)",
		DisableFlagParsing: true,
		RunE: func(_ *cobra.Command, args []string) error {
			err := runAPISub("components", args)
			if code, ok := childExitCode(err); ok {
				os.Exit(code)
			}
			return err
		},
	}
}

// newPluginsCmd is `maktaba-server plugins …` (Epic 54, story 54.10 §5): the plugins' admin
// routes for a headless home, with the components CLI's flags and exit codes, so the
// child's code is this process's too.
func newPluginsCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "plugins",
		Short:              "List, install, update, turn on or off, roll back or remove plugins; developer mode (delegates to maktaba-api)",
		DisableFlagParsing: true,
		RunE: func(_ *cobra.Command, args []string) error {
			err := runAPISub("plugins", args)
			if code, ok := childExitCode(err); ok {
				os.Exit(code)
			}
			return err
		},
	}
}

// newVideosCmd is `maktaba-server videos …` (Epic 7 story 7.23): the library's videos and
// their timed subtitles, read only, for whoever runs this machine's Maktaba.
func newVideosCmd() *cobra.Command {
	return homeCmd("videos", "List, search and export the videos with their timed subtitles, read only (delegates to maktaba-api)")
}

// newMCPCmd is `maktaba-server mcp` (story 7.23): the same reads for an AI app, which starts
// this command and talks to it over stdin and stdout.
func newMCPCmd() *cobra.Command {
	return homeCmd("mcp", "The library for an AI app on this machine, over stdio, read only (delegates to maktaba-api)")
}

// homeCmd is exitCodeCmd for the home alone. A joined machine holds the home's database
// settings for its roles; whoever sits at it has no account here to answer for what they may
// read.
func homeCmd(sub, short string) *cobra.Command {
	cmd := exitCodeCmd(sub, short)
	run := cmd.RunE
	cmd.RunE = func(c *cobra.Command, args []string) error {
		cfg, _, err := config.Load()
		if err != nil {
			return err
		}
		n, err := supervisor.NodeOf(cfg)
		if err != nil {
			return err
		}
		if err := onlyOnHome(sub, n); err != nil {
			return err
		}
		return run(c, args)
	}
	return cmd
}

func onlyOnHome(sub string, n config.NodeConfig) error {
	if n.Joined() {
		return fmt.Errorf("%s reads the whole library, so it runs on the home only: this machine is joined to one", sub)
	}
	return nil
}

// exitCodeCmd is delegateCmd with the child's exit code as this process's. A child that a
// signal ended (`… | head` closes its output) is a failure with nothing to add.
func exitCodeCmd(sub, short string) *cobra.Command {
	cmd := delegateCmd(sub, short)
	run := cmd.RunE
	cmd.RunE = func(c *cobra.Command, args []string) error {
		err := run(c, args)
		if code, ok := childExitCode(err); ok {
			os.Exit(code)
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(1)
		}
		return err
	}
	return cmd
}

// childExitCode is the exit code of a child that ran and failed.
func childExitCode(err error) (int, bool) {
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() > 0 {
		return ee.ExitCode(), true
	}
	return 0, false
}

func delegateCmd(sub, short string) *cobra.Command {
	return &cobra.Command{
		Use:                sub,
		Short:              short,
		DisableFlagParsing: true,
		RunE: func(_ *cobra.Command, args []string) error {
			return runAPISub(sub, args)
		},
	}
}

// runAPISub execs `maktaba-api <sub> <args...>` with the config-derived
// environment layered on so DATABASE_URL etc. flow through even when the
// operator only configured server.toml.
func runAPISub(sub string, args []string) error {
	bin, err := supervisor.LocateAPI("")
	if err != nil {
		return err
	}
	cfg, _, _ := config.Load()
	if _, err := bundledPostgres(context.Background(), &cfg, false); err != nil {
		return err
	}

	child := exec.Command(bin, append([]string{sub}, args...)...)
	child.Stdin = os.Stdin
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	// Config env first, real env last so an explicit shell override wins.
	env, err := supervisor.ChildEnv(supervisor.RoleAPI, cfg)
	if err != nil {
		return err
	}
	child.Env = append(env, os.Environ()...)
	return child.Run()
}
