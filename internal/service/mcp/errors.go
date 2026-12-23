package mcp

import (
	"context"
	"errors"
	"slices"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/hebcal/hebcal-api-go/internal/reqlog"
)

// registeredTools are the registered tools, the only values besides unknownTool
// that the error counter's tool label takes.
var registeredTools = []string{
	"convert-gregorian-to-hebrew",
	"convert-hebrew-to-gregorian",
	"yahrzeit",
	"torah-portion",
	"jewish-holidays-year",
	"daf-yomi",
	"shabbat-times",
	"zmanim",
}

// unknownTool labels a call to a tool that does not exist. The name itself is
// the client's to choose, so using it would let anyone grow the metric.
const unknownTool = "unknown"

var toolErrorsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "mcp_tool_errors_total",
	Help: "MCP tool calls answered with isError or a JSON-RPC error, by tool",
}, []string{"tool"})

func init() {
	// Start every series at zero, so that the first error is an increase.
	for _, name := range registeredTools {
		toolErrorsTotal.WithLabelValues(name)
	}
	toolErrorsTotal.WithLabelValues(unknownTool)
}

// recordErrors is SDK middleware that makes a failed call visible to the
// operator. MCP reports most failures inside an HTTP 200, as a JSON-RPC error
// or a tool result with isError set, so the status alone looks like success.
// The error text goes to the request's access-log line as "msg", and a failed
// tools/call is counted. Arguments the SDK rejects against a tool's schema
// never reach the tool, so this is the only place they can be seen. An
// errorCard is an ordinary result and is not recorded.
func recordErrors(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
		res, err := next(ctx, method, req)
		failure := err
		if r, ok := res.(*mcpsdk.CallToolResult); ok && r != nil && r.IsError && failure == nil {
			failure = toolError(r)
		}
		if failure == nil {
			return res, err
		}
		reqlog.FromContext(ctx).SetError(failure)
		if method == "tools/call" {
			toolErrorsTotal.WithLabelValues(toolLabel(req)).Inc()
		}
		return res, err
	}
}

// toolError is the error an isError result carries: the one it was built
// from, or else its first text block.
func toolError(r *mcpsdk.CallToolResult) error {
	if err := r.GetError(); err != nil {
		return err
	}
	for _, c := range r.Content {
		if tc, ok := c.(*mcpsdk.TextContent); ok {
			return errors.New(tc.Text)
		}
	}
	return errors.New("tool error")
}

// toolLabel is the counter label for a tools/call request.
func toolLabel(req mcpsdk.Request) string {
	if p, ok := req.GetParams().(*mcpsdk.CallToolParamsRaw); ok && p != nil && slices.Contains(registeredTools, p.Name) {
		return p.Name
	}
	return unknownTool
}
