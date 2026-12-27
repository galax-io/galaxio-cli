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
