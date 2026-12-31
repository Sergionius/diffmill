package cli

import (
	"context"
	"encoding/json"
	"io"
)

// SetupResult contains only allowlisted, machine-safe setup information.
type SetupResult struct {
	OK         bool
	ErrorCode  string
	NextAction string
	Data       any
	ExitCode   int
}

type SetupHandler func(context.Context, string, Options, io.Reader, io.Writer, io.Writer) SetupResult

func renderSetup(out, errOut io.Writer, result SetupResult, jsonMode bool) int {
	if jsonMode {
		response := JSONResponse{OK: result.OK, ErrorCode: result.ErrorCode, NextAction: result.NextAction, ExitCode: result.ExitCode, Data: result.Data}
		encodeJSON(out, response)
		return result.ExitCode
	}
	if result.OK {
		if result.Data != nil {
			renderSetupText(out, result.Data)
		}
		if result.NextAction != "" {
			io.WriteString(out, "next_action: "+result.NextAction+"\n")
		}
		return 0
	}
	io.WriteString(out, "state: failed\n")
	if result.ErrorCode != "" {
		io.WriteString(out, "error_code: "+result.ErrorCode+"\n")
	}
	if result.NextAction != "" {
		io.WriteString(out, "next_action: "+result.NextAction+"\n")
	}
	return result.ExitCode
}

func renderSetupText(out io.Writer, data any) {
	// Setup handlers provide already-safe text lines through this small type.
	if text, ok := data.(SetupText); ok {
		io.WriteString(out, text.Text)
		return
	}
	if raw, ok := data.(json.RawMessage); ok {
		_, _ = out.Write(raw)
		io.WriteString(out, "\n")
	}
}

type SetupText struct{ Text string }
