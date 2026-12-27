package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

const (
	outputText = "text"
	outputJSON = "json"
)

// outputFormat is the -o value of a command that prints one output as text or
// as json. It is checked as the flag is parsed, which cobra does before it
// answers --help, so that no invocation carrying an invalid value succeeds.
type outputFormat string

// String returns the format as -o names it.
func (f *outputFormat) String() string { return string(*f) }

// Type names the value in the help text.
func (f *outputFormat) Type() string { return "string" }

// Set accepts text and json, and refuses any other value.
func (f *outputFormat) Set(value string) error {
	switch value {
	case outputText, outputJSON:
		*f = outputFormat(value)
		return nil
	default:
		return fmt.Errorf("unsupported output format %q", value)
	}
}

// addOutputFlag gives cmd the -o flag that sets format, which is text unless
// the user asks for json.
func addOutputFlag(cmd *cobra.Command, format *outputFormat) {
	*format = outputText
	cmd.Flags().VarP(format, "output", "o", "output format: text or json")
}

// writeResult prints what cmd was asked for, value as json or text, in the
// format of -o. --quiet keeps it: without it the call would answer nothing.
func writeResult(cmd *cobra.Command, format outputFormat, value any, text func(io.Writer) error) error {
	if format == outputJSON {
		return writeJSON(cmd.OutOrStdout(), value)
	}

	return text(cmd.OutOrStdout())
}

// writeStatus prints how the work of cmd ended, value as json or text, in the
// format of -o. --quiet drops the text and keeps the json.
func writeStatus(cmd *cobra.Command, format outputFormat, value any, text func(io.Writer) error) error {
	return writeResult(cmd, format, value, func(io.Writer) error {
		return unlessQuiet(cmd, text)
	})
}

// unlessQuiet prints text to the standard output of cmd, or nothing under
// --quiet.
func unlessQuiet(cmd *cobra.Command, text func(io.Writer) error) error {
	if isQuiet(cmd) {
		return nil
	}

	return text(cmd.OutOrStdout())
}

func writeJSON(writer io.Writer, value any) error {
	payload, err := encodeJSON(value)
	if err != nil {
		return err
	}
	_, err = writer.Write(payload)
	return err
}

func encodeJSON(value any) ([]byte, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return append(payload, '\n'), nil
}
