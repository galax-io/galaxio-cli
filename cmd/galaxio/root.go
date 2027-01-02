// Package main contains the galaxio command-line application.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/fetch"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type globalOptions struct {
	noColor bool
	verbose bool
	quiet   bool
	// isChecked is set once the parsed command line reaches the check for a
	// misplaced password. An error of cobra from before that repeats what was
	// typed unchecked.
	isChecked bool
}

type contextKey struct{}

func globalOptsFromCmd(cmd *cobra.Command) *globalOptions {
	if ctx := cmd.Context(); ctx != nil {
		if opts, ok := ctx.Value(contextKey{}).(*globalOptions); ok {
			return opts
		}
	}
	return &globalOptions{}
}

func isQuiet(cmd *cobra.Command) bool {
	return globalOptsFromCmd(cmd).quiet
}

// isNoColor reports whether colour is switched off, by --no-color or NO_COLOR.
func isNoColor(cmd *cobra.Command) bool {
	return globalOptsFromCmd(cmd).noColor
}

func verboseLog(cmd *cobra.Command, format string, args ...any) {
	opts := globalOptsFromCmd(cmd)
	if !opts.verbose {
		return
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "[verbose] "+format+"\n", args...)
}

// newRootCommand builds the root command for the galaxio CLI.
func newRootCommand() *cobra.Command {
	return buildRootCommand(&globalOptions{})
}

// buildRootCommand builds the command tree with its global flags read into opts.
func buildRootCommand(opts *globalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:           "galaxio",
		Short:         "Enterprise command-line toolkit for Galaxio.",
		Long:          "Enterprise command-line toolkit for Galaxio platform workflows.",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       buildVersionString(),
		// cobra reports an unknown subcommand through the root's argument
		// validator, so this is where "galaxio bogus" becomes a usage error.
		// wrapUsageArgs below gives this validator, and every other one in the
		// tree, the type the exit code is read from.
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			opts.isChecked = true
			if err := refuseMisplacedPassword(cmd, args); err != nil {
				return err
			}
			if opts.verbose && opts.quiet {
				return UsageError{Err: fmt.Errorf("--verbose and --quiet cannot be used together")}
			}
			if opts.noColor || os.Getenv("NO_COLOR") != "" {
				opts.noColor = true
			}
			cmd.SetContext(context.WithValue(cmd.Context(), contextKey{}, opts))
			return nil
		},
	}

	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return UsageError{Err: err}
	})

	cmd.PersistentFlags().BoolVar(&opts.noColor, "no-color", false, "disable colored output")
	cmd.PersistentFlags().BoolVarP(&opts.verbose, "verbose", "v", false, "enable verbose diagnostic output")
	cmd.PersistentFlags().BoolVarP(&opts.quiet, "quiet", "q", false, "suppress non-essential output")

	cmd.AddCommand(newDoctorCommand())
	cmd.AddCommand(newGenerateCommand())
	cmd.AddCommand(newReportCommand())
	cmd.AddCommand(newTemplateCommand())
	cmd.AddCommand(newUpdateCommand())
	cmd.AddCommand(newVersionCommand())

	addBuiltinCommands(cmd)
	wrapUsageArgs(cmd)

	return cmd
}

// addBuiltinCommands adds the help and completion commands, which cobra would
// only build during Execute, so that wrapUsageArgs reaches their validators, and
// makes a topic neither of them knows an argument error. Both Init calls are
// idempotent and cobra repeats them.
func addBuiltinCommands(root *cobra.Command) {
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for _, child := range root.Commands() {
		switch child.Name() {
		case "help":
			child.Args = helpTopic
		case "completion":
			child.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
		}
	}
}

// helpTopic refuses the arguments of "help" that name no command.
func helpTopic(cmd *cobra.Command, args []string) error {
	if _, rest, err := cmd.Root().Find(args); err != nil || len(rest) > 0 {
		return fmt.Errorf("unknown help topic %q", strings.Join(args, " "))
	}

	return nil
}

// usageArgs gives an argument validator's error the type the exit code is read
// from. A validator that already reported a usage error is left as it is, so
// that wrapping a command twice cannot nest one inside another.
func usageArgs(validate cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		err := validate(cmd, args)
		if err == nil {
			return nil
		}

		var usage UsageError
		if errors.As(err, &usage) {
			return err
		}

		return UsageError{Err: err}
	}
}

// wrapUsageArgs applies usageArgs to cmd and everything beneath it, so that a
// bad argument list exits 2 whoever wrote the command — this package or cobra.
//
// A command that sets no validator is left alone: cobra then applies its own
// default, which accepts what the command accepts and reports nothing to
// classify.
func wrapUsageArgs(cmd *cobra.Command) {
	if cmd.Args != nil {
		cmd.Args = usageArgs(cmd.Args)
	}

	for _, sub := range cmd.Commands() {
		wrapUsageArgs(sub)
	}
}

func execute(args []string, stdout io.Writer, stderr io.Writer) int {
	return executeContext(context.Background(), args, stdout, stderr)
}

// executeContext runs the CLI under ctx, reports a failure on stderr and returns
// the exit code.
func executeContext(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	err := runCommand(ctx, args, stdout, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Error: %s\n", redactArgs(err.Error(), args))
	}

	return exitCode(err)
}

// redactArgs gives message without the user, password and query secrets of any
// address among args: an error of a command may repeat one as typed.
func redactArgs(message string, args []string) string {
	for _, arg := range args {
		for _, value := range typedValues(arg) {
			message = fetch.Redact(message, value)
		}
	}

	return message
}

// longFlag is the name of a flag written in one argument with its value.
var longFlag = regexp.MustCompile(`^--[\w-]+=`)

// typedValues gives the values arg may be read as: without the name of its long
// flag, or whole and also without the letter of its short one, and what follows
// each "=" before an address, whose own "=" is a part of it.
func typedValues(arg string) []string {
	values := []string{arg}
	if name := longFlag.FindString(arg); name != "" {
		values = []string{arg[len(name):]}
	} else if len(arg) > 2 && arg[0] == '-' && arg[1] != '-' {
		values = append(values, strings.TrimPrefix(arg[2:], "="))
	}
	last := values[len(values)-1]
	for key, value, found := strings.Cut(last, "="); found && !strings.Contains(key, "://"); key, value, found = strings.Cut(value, "=") {
		values = append(values, value)
	}

	return values
}

// isHidden reports an argument that may not be printed as it was typed.
func isHidden(arg string) bool {
	return slices.ContainsFunc(typedValues(arg), func(value string) bool {
		return fetch.WithoutCredentials(value) != value
	})
}

// holdsPassword reports an argument with a user or a password of an address.
func holdsPassword(arg string) bool {
	return slices.ContainsFunc(typedValues(arg), fetch.HasPassword)
}

// refuseMisplacedPassword refuses a parsed command line with a password
// anywhere but where one is taken: the value of --registry, a --set Key=Value
// and the source of "template validate". It names the place and never what was
// typed there. A line to complete has had such values replaced already.
func refuseMisplacedPassword(cmd *cobra.Command, args []string) error {
	if cmd.Name() == cobra.ShellCompRequestCmd {
		return nil
	}
	takesSource := cmd.CommandPath() == "galaxio template validate"
	for _, arg := range args {
		switch {
		case takesSource && !fetch.IsShown(arg):
			return UsageError{Err: fmt.Errorf("the source is not an http(s) address, a github: source or a directory; %s",
				fetch.HowToWriteAnAddress)}
		case !takesSource && fetch.HasPassword(arg):
			return refusedPassword("an argument")
		}
	}

	var err error
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if err == nil {
			err = refusedFlag(flag)
		}
	})

	return err
}

// refusedFlag refuses the value of a flag. --registry takes what may be read,
// and --repo and --version name nothing with an "@". Any other flag may name a
// new file with one, so of those only an address, written with "://", is
// refused.
func refusedFlag(flag *pflag.Flag) error {
	value := flag.Value.String()
	switch flag.Name {
	case "registry":
		if !fetch.IsShown(value) {
			return UsageError{Err: fmt.Errorf("--registry is not an http(s) address, a github: source or a directory; %s",
				fetch.HowToWriteAnAddress)}
		}
	case "repo", "version":
		if strings.Contains(value, "@") || strings.Contains(value, "%40") {
			return UsageError{Err: fmt.Errorf(`--%s takes no "@"`, flag.Name)}
		}
	case "set":
	default:
		if strings.Contains(value, "://") && fetch.HasPassword(value) {
			return refusedPassword("--" + flag.Name)
		}
	}

	return nil
}

func refusedPassword(place string) error {
	return UsageError{Err: fmt.Errorf("%s holds an address with a password, which is taken only by --registry "+
		`and "template validate", and in a --set Key=Value; %s`, place, fetch.HowToWriteAnAddress)}
}

// runCommand runs the command args name and returns its error, a UsageError or a
// RuntimeError: a command types only its usage errors. Cancelling ctx
// stops the work a command is doing: reading a run is the long one, and it polls
// ctx as it walks. Without a context reaching this far, that poll could never
// fire and the only way to stop a multi-gigabyte read would be to kill the
// process.
func runCommand(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) error {
	opts := &globalOptions{}
	cmd := buildRootCommand(opts)
	if isCompletionRequest(args) {
		args = withoutPasswords(args)
	}
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)

	err := cmd.ExecuteContext(ctx)
	if err != nil && !opts.isChecked && slices.ContainsFunc(args, holdsPassword) {
		return UsageError{Err: errors.New("the command line is not valid; " +
			"it holds an address with a password, so it is not repeated")}
	}

	return typedError(err)
}

// isCompletionRequest reports the arguments a shell completion script runs the
// command with.
func isCompletionRequest(args []string) bool {
	return len(args) > 0 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd)
}

// withoutPasswords gives args with a word in place of each one that may not be
// repeated: completion needs none of them, and cobra repeats a line it cannot
// parse, past the writers it was given.
func withoutPasswords(args []string) []string {
	safe := slices.Clone(args)
	for i, arg := range safe {
		if isHidden(arg) {
			safe[i] = "hidden"
		}
	}

	return safe
}

func buildVersionString() string {
	return versionInfo().CleanVersion()
}
