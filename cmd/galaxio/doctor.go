package main

import (
	"fmt"

	"github.com/galax-io/galaxio-cli/internal/templatecatalog"
	"github.com/spf13/cobra"
)

func newDoctorCommand() *cobra.Command {
	var registry string
	var output outputFormat

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check galaxio configuration and dependencies.",
		Long:  "Check galaxio configuration, template registry access, and template pack manifests.",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.NoArgs(cmd, args); err != nil {
				return UsageError{Err: err}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			registrySource, err := resolveTemplateRegistry(registry)
			if err != nil {
				return err
			}
			verboseLog(cmd, "checking registry: %s", registrySource)

			fetcher := templatecatalog.SourceFetcher{}
			templates, err := fetcher.ListTemplates(cmd.Context(), registrySource)
			if err != nil {
				return err
			}

			if output == outputJSON {
				return writeJSON(cmd.OutOrStdout(), doctorOutput{
					Registry:        registrySource,
					Status:          "ok",
					TemplateEntries: len(templates),
				})
			}

			if isQuiet(cmd) {
				return nil
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "OK template registry: %s\n", registrySource)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "OK template entries: %d\n", len(templates))
			return err
		},
	}

	cmd.Flags().StringVar(&registry, "registry", "", "template registry source")
	addOutputFlag(cmd, &output)

	return cmd
}

type doctorOutput struct {
	Registry        string `json:"registry"`
	Status          string `json:"status"`
	TemplateEntries int    `json:"templateEntries"`
}
