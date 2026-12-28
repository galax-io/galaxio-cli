package main

import (
	"github.com/galax-io/galaxio-cli/internal/codegen/parser"
	"github.com/spf13/cobra"
)

func newGenerateSwaggerCommand(opts *generateOptions) *cobra.Command {
	return newGenerateFormatCommand(opts, &cobra.Command{
		Use:   "swagger",
		Short: "Generate Gatling scripts from Swagger 2.0 or OpenAPI 3.",
		Long:  "Generate Scala/sbt Gatling source files from a Swagger 2.0 or OpenAPI 3 specification.",
	}, func() generateFormat {
		return generateFormat{name: "swagger", parser: parser.NewSwaggerParser()}
	})
}
