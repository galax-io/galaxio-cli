package main

import (
	"fmt"

	"github.com/galax-io/galaxio-cli/internal/buildinfo"
	"github.com/spf13/cobra"
)

func newVersionCommand() *cobra.Command {
	var output outputFormat

	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print version information.",
		Long:  "Print version, commit, and build date information for the galaxio binary.",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.NoArgs(cmd, args); err != nil {
				return UsageError{Err: err}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			info := versionInfo()
			if output == outputJSON {
				return writeJSON(cmd.OutOrStdout(), versionOutput{
					Version: info.CleanVersion(),
					Commit:  info.Commit,
					Date:    info.Date,
				})
			}

			_, err := fmt.Fprintln(cmd.OutOrStdout(), info.String())
			return err
		},
	}

	addOutputFlag(cmd, &output)

	return cmd
}

type versionOutput struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

func versionInfo() buildinfo.Info {
	return buildinfo.Current()
}
