package main

import (
	"fmt"
	"io"

	"github.com/galax-io/galaxio-cli/internal/fetch"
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
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			registrySource, err := resolveTemplateRegistry(registry)
			if err != nil {
				return err
			}
			verboseLog(cmd, "checking registry: %s", fetch.WithoutCredentials(registrySource))

			fetcher := templatecatalog.SourceFetcher{}
			templates, err := fetcher.ListTemplates(cmd.Context(), registrySource)
			if err != nil {
				return err
			}

			shown := fetch.Mask(registrySource)

			return writeStatus(cmd, output, doctorOutput{
				Registry:        shown,
				Status:          "ok",
				TemplateEntries: len(templates),
			}, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "OK template registry: %s\nOK template entries: %d\n", shown, len(templates))
				return err
			})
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
