package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mattn/go-isatty"
)

// Release builds set this whole, delimited string with -X. The packager reads
// the same value from foreign executables without having to execute them.
var versionStamp string

var Version = productVersion()

func productVersion() string {
	if versionStamp == "" {
		return "0.6.0"
	}
	return strings.TrimSuffix(strings.TrimPrefix(versionStamp, "CouchFusion[v"), "]")
}

type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

type Command func(context.Context, []string) error

type Commands struct {
	Init        Command
	New         Command
	CreateLayer Command
	UI          Command
}

type ExitError struct {
	Code int
	Err  error
}

func (e ExitError) Error() string {
	if e.Err == nil {
		return "command failed"
	}
	return e.Err.Error()
}

func (e ExitError) Unwrap() error {
	return e.Err
}

func Run(ctx context.Context, args []string, streams IO, commands Commands) error {
	streams = streams.withDefaults()
	// Any redirected stream is enough to preserve the automation contract.
	interactive := terminal(streams.In) && terminal(streams.Out) && terminal(streams.Err)
	return run(ctx, args, streams, commands, interactive)
}

func terminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && file != nil && (isatty.IsTerminal(file.Fd()) || isatty.IsCygwinTerminal(file.Fd()))
}

func run(ctx context.Context, args []string, streams IO, commands Commands, interactive bool) error {
	if len(args) == 0 {
		if interactive {
			return dispatch(ctx, "ui", nil, commands.UI)
		}
		return ExitError{Code: 2, Err: errors.New("command required")}
	}

	if interactive && (args[0] == "init" || args[0] == "new" || args[0] == "create_layer") {
		_, _ = fmt.Fprintf(streams.Err, "Terminal setup with %s is deprecated. Run couchfusion to use the web workbench.\n", args[0])
	}
	switch args[0] {
	case "version", "--version", "-v":
		_, err := fmt.Fprintln(streams.Out, Version)
		return err
	case "init":
		return dispatch(ctx, "init", args[1:], commands.Init)
	case "new":
		return dispatch(ctx, "new", args[1:], commands.New)
	case "create_layer":
		return dispatch(ctx, "create_layer", args[1:], commands.CreateLayer)
	case "ui":
		return dispatch(ctx, "ui", args[1:], commands.UI)
	default:
		return ExitError{Code: 2, Err: fmt.Errorf("unknown command: %s", args[0])}
	}
}

func dispatch(ctx context.Context, name string, args []string, command Command) error {
	if command == nil {
		return ExitError{Code: 1, Err: fmt.Errorf("%s command is unavailable", name)}
	}
	err := command(ctx, args)
	if err == nil {
		return nil
	}
	var exitError ExitError
	if errors.As(err, &exitError) {
		return err
	}
	return ExitError{Code: 1, Err: err}
}

func (streams IO) withDefaults() IO {
	if streams.In == nil {
		streams.In = strings.NewReader("")
	}
	if streams.Out == nil {
		streams.Out = io.Discard
	}
	if streams.Err == nil {
		streams.Err = io.Discard
	}
	return streams
}
