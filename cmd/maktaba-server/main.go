// Command maktaba-server is the unified Maktaba entry point: one binary
// that supervises the API, streaming, and pipeline services, serves the
// embedded web UI, and carries every CLI subcommand an installer needs
// (setup, update, uninstall, migrate, adduser, keys, models).
//
// It deliberately owns lifecycle + configuration only — the heavy
// service logic lives in the existing api/streaming/pipeline codebases,
// which this binary launches as managed child processes driven by a
// single server.toml (see internal/supervisor + internal/config).
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/adopt"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/version"
)

func main() {
	// the elevated run a move into the Windows app makes to give the app's
	// programs their firewall rules (Epic 38 story 38.13): before anything
	// else, as nothing else is this run's to do
	if len(os.Args) > 1 && os.Args[1] == adopt.FirewallHelperArg {
		os.Exit(adopt.FirewallHelper(os.Args[2:]))
	}
	if err := newRootCmd().Execute(); err != nil {
		// Cobra already prints the error; exit non-zero for scripts.
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "maktaba-server",
		Short:         "Maktaba unified server + installer CLI",
		Long:          rootLong,
		SilenceUsage:  true,
		SilenceErrors: false,
		Version:       version.String(),
		// Epic 36 story 36.2 / Epic 38 story 38.1: an install made before this
		// platform's paths (~/Library/Application Support/Maktaba on a Mac,
		// %LOCALAPPDATA%\Maktaba on Windows) comes into them before any command
		// reads it: a Mac install moves, a Windows one's config and keys are copied
		// (the originals stay for whatever still reads them; node.json is never
		// copied, it stays where it is, config.NodeConfigPath). Never inside
		// the desktop app's payload (config.InAppPayload): an older install comes
		// into the app only through its move, which keeps the old one for going back.
		PersistentPreRunE: func(*cobra.Command, []string) error {
			exe, _ := os.Executable()
			lines, err := config.MigrateDirs(exe)
			for _, l := range lines {
				fmt.Fprintln(os.Stderr, l)
			}
			if err != nil {
				return fmt.Errorf("bring this install into %s: %w", config.LocalDirs().Config, err)
			}
			return nil
		},
	}
	// Print our richer version line for `--version`.
	root.SetVersionTemplate("{{.Version}}\n")

	root.AddCommand(
		newServeCmd(),
		newSetupCmd(),
		newUpdateCmd(),
		newRestoreCmd(),
		newStorageCmd(),
		newStagesCmd(),
		newBackupsCmd(),
		newUninstallCmd(),
		newModelsCmd(),
		newMigrateCmd(),
		newAddUserCmd(),
		newKeysCmd(),
		newReviewHomeCmd(),
		newLicenseCmd(),
		newComponentsCmd(),
		newPluginsCmd(),
		newVideosCmd(),
		newMCPCmd(),
		newMigrateFromDevCmd(),
		newAdoptCmd(),
		newServiceCmd(),
		newRuntimeCmd(),
		newFFmpegCmd(),
		newContainerCmd(),
		newHealthcheckCmd(),
		newReleaseOfflineCmd(),
		newLogsCmd(),
		newPluginsSandboxRunCmd(),
		newRunnerSandboxRunCmd(),
	)
	return root
}

const rootLong = `maktaba-server runs all of Maktaba from a single binary.

  maktaba-server setup     First-run wizard: write config, run migrations
  maktaba-server serve     Start the API, streaming, pipeline, and web UI
  maktaba-server update    Self-update to the latest release
  maktaba-server restore   Put the library database back from a backup
  maktaba-server storage   Where Maktaba keeps its data (show), its move to another disk (move <dir>)
  maktaba-server backups   The library database's backups: their folder, schedule and dumps (show, set)
  maktaba-server uninstall Guided teardown
  maktaba-server models    Manage Whisper transcription models
  maktaba-server migrate   Run database migrations
  maktaba-server adduser   Seed the first admin user
  maktaba-server keys      Generate or rotate JWT signing keys
  maktaba-server license   Apply or show the home's license (apply <file>, status)
  maktaba-server components  List, turn on, off, stop or start the components (list, show, enable, disable, stop, start, bundle)
  maktaba-server videos    List, search and export the videos with their timed subtitles
  maktaba-server mcp       The library for an AI app on this machine (MCP over stdio), read only
  maktaba-server migrate-from-dev  Move the developer stack into Maktaba.app
  maktaba-server adopt     The Maktaba this PC runs outside the app (its move, undo)
  maktaba-server service   The systemd user service of the Linux app
  maktaba-server runtime   The Linux app's runtime copy of the server payload
  maktaba-server ffmpeg    Check the ffmpeg every role runs (on Linux, the distribution's)

Configuration lives in server.toml (see 'maktaba-server setup').`
