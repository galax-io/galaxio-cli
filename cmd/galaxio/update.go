package main

import (
	"fmt"
	"io"
	"os"

	"github.com/galax-io/galaxio-cli/internal/selfupdate"
	"github.com/spf13/cobra"
)

type updateOptions struct {
	repo    string
	version string
	dryRun  bool
	output  outputFormat
}

func newUpdateCommand() *cobra.Command {
	opts := &updateOptions{}

	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update galaxio to a newer release.",
		Long:  "Update galaxio by downloading a verified binary from GitHub Releases.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			executable, err := os.Executable()
			if err != nil {
				return fmt.Errorf("resolve executable path: %w", err)
			}

			result, err := selfupdate.Updater{}.Run(cmd.Context(), selfupdate.Options{
				Repo:           opts.repo,
				TargetVersion:  opts.version,
				CurrentVersion: versionInfo().CleanVersion(),
				Executable:     executable,
				DryRun:         opts.dryRun,
			})
			if err != nil {
				return err
			}

			return printUpdateResult(cmd, result, opts.output)
		},
	}

	cmd.Flags().StringVar(&opts.repo, "repo", "galax-io/galaxio-cli", "GitHub repository to update from")
	cmd.Flags().StringVar(&opts.version, "version", "", "target version to install")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "check for an update without installing it")
	addOutputFlag(cmd, &opts.output)

	return cmd
}

func printUpdateResult(cmd *cobra.Command, result selfupdate.Result, output outputFormat) error {
	return writeStatus(cmd, output, result, func(w io.Writer) error {
		var err error
		switch {
		case result.Updated:
			_, err = fmt.Fprintf(w, "Updated galaxio from %s to %s\n", result.CurrentVersion, result.TargetVersion)
		case result.DryRun && result.AssetName != "":
			_, err = fmt.Fprintf(w, "Update available: %s -> %s (%s)\n", result.CurrentVersion, result.TargetVersion, result.AssetName)
		default:
			_, err = fmt.Fprintf(w, "galaxio is already up to date (%s)\n", result.CurrentVersion)
		}
		return err
	})
}
