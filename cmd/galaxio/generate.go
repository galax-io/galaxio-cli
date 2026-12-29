package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/codegen"
	"github.com/galax-io/galaxio-cli/internal/codegen/parser"
	"github.com/galax-io/galaxio-cli/internal/codegen/project"
	"github.com/spf13/cobra"
)

const generateTemplateScalaSBT = "scala-sbt"

type generateOptions struct {
	from        string
	template    string
	dest        string
	pkg         string
	ifExists    string
	ifExistsSet bool
	registry    string
	valuesFile  string
	values      []string
	init        bool
	// includeStatic is only used by `generate har`.
	includeStatic bool
}

func newGenerateCommand() *cobra.Command {
	opts := &generateOptions{
		template: "scala-sbt",
		dest:     ".",
		pkg:      "com.example.perf",
		ifExists: "suffix",
	}

	cmd := &cobra.Command{
		Use:   "generate",
		Short: "Generate code from API specifications.",
		Long:  "Generate Gatling load-test source files from supported API specifications.",
		Example: strings.Join([]string{
			"  galaxio generate swagger --from ./petstore.yaml",
			"  galaxio generate har --from ./recording.har",
			"  galaxio generate postman --from ./collection.json",
			"  galaxio generate swagger --from ./petstore.yaml --dest ./out",
			"  galaxio generate swagger --from ./petstore.yaml --package org.example.performance --output json",
		}, "\n"),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	cmd.PersistentFlags().StringVar(&opts.from, "from", "", "path to the source file: Swagger or OpenAPI, HAR, or Postman collection")
	cmd.PersistentFlags().StringVar(&opts.template, "template", opts.template, "Gatling DSL template pack")
	cmd.PersistentFlags().StringVar(&opts.dest, "dest", opts.dest, "output directory")
	cmd.PersistentFlags().StringVar(&opts.pkg, "package", opts.pkg, "base package for generated code")
	cmd.PersistentFlags().StringVar(&opts.ifExists, "if-exists", opts.ifExists, "conflict strategy: suffix, merge, skip, overwrite")
	cmd.PersistentFlags().StringVar(&opts.registry, "registry", "", "template registry source used by --init")
	cmd.PersistentFlags().StringVar(&opts.valuesFile, "values", "", "YAML file with template values used by --init")
	cmd.PersistentFlags().StringArrayVar(&opts.values, "set", nil, "template value in Key=Value form used by --init")
	cmd.PersistentFlags().BoolVar(&opts.init, "init", false, "initialize a full project scaffold before overlaying generated files")

	cmd.AddCommand(newGenerateSwaggerCommand(opts))
	cmd.AddCommand(newGenerateHARCommand(opts))
	cmd.AddCommand(newGeneratePostmanCommand(opts))

	return cmd
}

// generateFormat is one input format of generate: the word its messages use and
// the parser that reads it.
type generateFormat struct {
	name   string
	parser parser.Parser
	// includeStatic is the --include-static of a format that has the flag, and
	// nil for the others.
	includeStatic *bool
}

type generateOutput struct {
	Template         string   `json:"template"`
	Source           string   `json:"source"`
	Destination      string   `json:"destination"`
	Package          string   `json:"package"`
	IfExists         string   `json:"ifExists"`
	Warnings         []string `json:"warnings,omitempty"`
	Init             bool     `json:"init"`
	IncludeStatic    *bool    `json:"includeStatic,omitempty"`
	Actions          int      `json:"actions"`
	Scenarios        int      `json:"scenarios"`
	BodyFiles        int      `json:"bodyFiles"`
	FilesWritten     int      `json:"filesWritten"`
	FilesSkipped     int      `json:"filesSkipped"`
	FilesConflicted  int      `json:"filesConflicted"`
	FilesOverwritten int      `json:"filesOverwritten"`
}

// newGenerateFormatCommand completes cmd, which holds the texts of a format, to
// a command that generates from the format choose returns. choose is called once
// the flags are parsed.
func newGenerateFormatCommand(opts *generateOptions, cmd *cobra.Command, choose func() generateFormat) *cobra.Command {
	var output outputFormat

	cmd.Args = cobra.NoArgs
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := validateGenerateTemplateOptions(*opts); err != nil {
			return err
		}
		opts.ifExistsSet = cmd.Flags().Changed("if-exists")

		result, err := runGenerate(cmd.Context(), *opts, choose())
		if err != nil {
			return err
		}
		if err := writeGenerateWarnings(cmd.ErrOrStderr(), result.Warnings); err != nil {
			return err
		}

		return writeStatus(cmd, output, result, result.writeText)
	}

	addOutputFlag(cmd, &output)

	return cmd
}

func (o generateOutput) writeText(w io.Writer) error {
	_, err := fmt.Fprintf(
		w,
		"Generated %d action files, %d scenario files, %d body files in %s\nFiles written: %d, skipped: %d, conflicts: %d, overwritten: %d\n",
		o.Actions,
		o.Scenarios,
		o.BodyFiles,
		o.Destination,
		o.FilesWritten,
		o.FilesSkipped,
		o.FilesConflicted,
		o.FilesOverwritten,
	)
	return err
}

func validateGenerateTemplateOptions(opts generateOptions) error {
	if strings.TrimSpace(opts.from) == "" {
		return UsageError{Err: fmt.Errorf("required flag(s) \"from\" not set")}
	}
	if strings.TrimSpace(opts.template) != generateTemplateScalaSBT {
		return UsageError{Err: fmt.Errorf("unknown generate template %q", opts.template)}
	}
	if err := codegen.ValidateIfExistsStrategy(opts.ifExists); err != nil {
		return UsageError{Err: err}
	}
	return nil
}

func runGenerate(ctx context.Context, opts generateOptions, format generateFormat) (generateOutput, error) {
	payload, err := os.ReadFile(opts.from)
	if err != nil {
		return generateOutput{}, fmt.Errorf("read %s input: %w", format.name, err)
	}

	spec, err := format.parser.Parse(ctx, payload)
	if err != nil {
		return generateOutput{}, fmt.Errorf("parse %s input: %w", format.name, err)
	}

	target := project.Options{Destination: opts.dest, Package: opts.pkg, IfExists: opts.ifExists, Source: sourceName(opts.from)}
	if opts.init {
		target.Scaffold, err = generateScaffold(opts)
		if err != nil {
			return generateOutput{}, fmt.Errorf("write generated files: %w", err)
		}
	}

	if err := ctx.Err(); err != nil {
		return generateOutput{}, fmt.Errorf("write generated files: %w", err)
	}

	summary, err := project.Write(ctx, spec, target)
	if err != nil {
		return generateOutput{}, err
	}

	return generateOutput{
		Template:         opts.template,
		Source:           opts.from,
		Destination:      summary.Destination,
		Package:          opts.pkg,
		IfExists:         opts.ifExists,
		Warnings:         summary.Warnings,
		Init:             opts.init,
		IncludeStatic:    format.includeStatic,
		Actions:          summary.Actions,
		Scenarios:        summary.Scenarios,
		BodyFiles:        summary.BodyFiles,
		FilesWritten:     summary.Written,
		FilesSkipped:     summary.Skipped,
		FilesConflicted:  summary.Conflicted,
		FilesOverwritten: summary.Overwritten,
	}, nil
}

// generateScaffold returns the project template of --init with its values. It
// refuses a destination with files in it unless --if-exists is given.
func generateScaffold(opts generateOptions) (*project.Scaffold, error) {
	occupied, err := dirHasEntries(opts.dest)
	if err != nil {
		return nil, err
	}
	if occupied && !opts.ifExistsSet {
		return nil, fmt.Errorf("destination %q already contains files; rerun with --if-exists to allow project regeneration", opts.dest)
	}

	values, err := resolveGenerateTemplateValues(opts)
	if err != nil {
		return nil, err
	}
	registry, err := resolveTemplateRegistry(opts.registry)
	if err != nil {
		return nil, err
	}

	return &project.Scaffold{
		Registry: registry,
		Template: templateRefForGenerateTemplate(opts.template),
		Values:   values,
	}, nil
}

// sourceName returns the name of the source file for the generated files. A
// stream has none.
func sourceName(from string) string {
	if info, err := os.Stat(from); err != nil || !info.Mode().IsRegular() {
		return "the input"
	}

	return filepath.Base(from)
}

// writeGenerateWarnings prints the warnings, each with the word warning.
func writeGenerateWarnings(stderr io.Writer, warnings []string) error {
	const prefix = "warning: "
	for _, warning := range warnings {
		warning = prefix + strings.TrimPrefix(warning, prefix)
		if _, err := fmt.Fprintln(stderr, warning); err != nil {
			return err
		}
	}
	return nil
}

func resolveGenerateTemplateValues(opts generateOptions) (map[string]string, error) {
	values, err := loadTemplateValues(opts.valuesFile)
	if err != nil {
		return nil, err
	}
	setValues, err := parseTemplateValues(opts.values)
	if err != nil {
		return nil, err
	}
	for key, value := range setValues {
		values[key] = value
	}

	if strings.TrimSpace(values["Name"]) == "" {
		destination, err := filepath.Abs(opts.dest)
		if err != nil {
			return nil, fmt.Errorf("resolve destination %q: %w", opts.dest, err)
		}
		values["Name"] = filepath.Base(destination)
	}
	if strings.TrimSpace(values["NameWord"]) == "" {
		values["NameWord"] = codegen.DeriveNameWord(values["Name"])
	}
	values["Package"] = opts.pkg
	values["PackagePath"] = strings.ReplaceAll(opts.pkg, ".", "/")

	return values, nil
}

func templateRefForGenerateTemplate(templateName string) string {
	if strings.Contains(templateName, "/") {
		return templateName
	}
	return "gatling/" + templateName
}

func dirHasEntries(path string) (bool, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return len(entries) > 0, nil
}
