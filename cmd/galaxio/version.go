package main

import (
	"fmt"
	"io"

	"github.com/galax-io/galaxio-cli/internal/buildinfo"
	"github.com/spf13/cobra"
)

func newVersionCommand() *cobra.Command {
	var output outputFormat

	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print version information.",
		Long:  "Print version, commit, and build date information for the galaxio binary.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			info := versionInfo()

			return writeResult(cmd, output, versionOutput{
				Version: info.CleanVersion(),
				Commit:  info.Commit,
				Date:    info.Date,
			}, func(w io.Writer) error {
				_, err := fmt.Fprintln(w, info.String())
				return err
			})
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
