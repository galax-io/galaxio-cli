package main

import (
	"github.com/galax-io/galaxio-cli/internal/codegen/parser"
	"github.com/spf13/cobra"
)

func newGenerateHARCommand(opts *generateOptions) *cobra.Command {
	cmd := newGenerateFormatCommand(opts, &cobra.Command{
		Use:   "har",
		Short: "Generate Gatling scripts from HAR 1.2 recordings.",
		Long:  "Generate Scala/sbt Gatling source files from a browser-exported HAR 1.2 recording.",
	}, func() generateFormat {
		return generateFormat{
			name:          "har",
			parser:        parser.NewHARParser(opts.includeStatic),
			includeStatic: &opts.includeStatic,
		}
	})

	cmd.Flags().BoolVar(&opts.includeStatic, "include-static", false, "include static resources such as images, CSS, JS, and fonts")

	return cmd
}
