package main

import (
	"github.com/galax-io/galaxio-cli/internal/codegen/parser"
	"github.com/spf13/cobra"
)

func newGeneratePostmanCommand(opts *generateOptions) *cobra.Command {
	return newGenerateFormatCommand(opts, &cobra.Command{
		Use:   "postman",
		Short: "Generate Gatling scripts from Postman collections.",
		Long:  "Generate Scala/sbt Gatling source files from a Postman Collection v2.1 export.",
	}, func() generateFormat {
		return generateFormat{name: "postman", parser: parser.NewPostmanParser()}
	})
}
