package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aloki-alok/mctop/internal/eval"
	"github.com/aloki-alok/mctop/internal/fix"
	"github.com/aloki-alok/mctop/internal/lint"
	"github.com/aloki-alok/mctop/internal/oauth"
	"github.com/aloki-alok/mctop/internal/spec"
	"github.com/aloki-alok/mctop/mcpclient"
)

const maxEvalRuns = 20

type targetIn struct {
	Target  string            `json:"target" jsonschema:"the MCP server to check: a command to spawn over stdio, such as 'uvx mcp-server-time', or an http(s) URL"`
	Headers map[string]string `json:"headers,omitempty" jsonschema:"HTTP headers to send, such as Authorization: Bearer <token>"`
	SSE     bool              `json:"sse,omitempty" jsonschema:"use the legacy HTTP+SSE transport instead of streamable HTTP"`
}

type entry struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type inspectOut struct {
	Server    string  `json:"server"`
	Version   string  `json:"version"`
	Protocol  string  `json:"protocol"`
	Tools     []entry `json:"tools"`
	Resources []entry `json:"resources"`
	Prompts   []entry `json:"prompts"`
}

type lintOut struct {
	Server string `json:"server"`
	lint.Report
}

type callIn struct {
	targetIn
	Tool      string         `json:"tool" jsonschema:"the name of the tool to call on the target server"`
	Arguments map[string]any `json:"arguments,omitempty" jsonschema:"the tool's arguments, matching its input schema"`
}

type callOut struct {
	IsError    bool   `json:"is_error"`
	Text       string `json:"text"`
	Structured any    `json:"structured,omitempty"`
}

type specIn struct {
	Path string `json:"path" jsonschema:"absolute path to a spec YAML file, as written by mctop record or by hand"`
}

type specOut struct {
	Passed  int           `json:"passed"`
	Failed  int           `json:"failed"`
	Results []spec.Result `json:"results"`
}

type evalIn struct {
	TasksPath string   `json:"tasks_path" jsonschema:"absolute path to a tasks YAML file; failure transcripts are saved next to it under .mctop/eval. Format: server: {url: http://...} or {command: ...}; runs: N; tasks: a list of {name, prompt, expect: {tools: [tool names], answer_contains: text}, max_steps}"`
	Models    []string `json:"models" jsonschema:"models to run as provider:name, such as openai:gpt-4.1-mini or anthropic:claude-sonnet-5-5"`
	Runs      int      `json:"runs,omitempty" jsonschema:"runs per task and model, at most 20; defaults to the file's runs, or 5"`
	Modes     []string `json:"modes,omitempty" jsonschema:"how the agent reaches the tools, each reported as its own row: tools (direct tool calls, the default) and code (one run_code tool that runs JavaScript against typed functions for the tools)"`
	Chaos     []string `json:"chaos,omitempty" jsonschema:"faults to inject on the first call of each tool, each reported as its own row: timeout, rate-limit, duplicate (the call lands but reports a timeout), partial, slow"`
}

type fixIn struct {
	TasksPath string `json:"tasks_path" jsonschema:"absolute path to a tasks YAML file, in the same format as eval; tasks with expect.check are refused"`
	Model     string `json:"model" jsonschema:"the agent model to improve the tools for, as provider:name"`
	Proposer  string `json:"proposer,omitempty" jsonschema:"the model that writes the patch; defaults to model"`
	Runs      int    `json:"runs,omitempty" jsonschema:"runs per task; runs x tasks x 2 (before and after) must be at most 20; defaults to the file's runs, or 5"`
}

type evalFailure struct {
	Task       string `json:"task"`
	Model      string `json:"model"`
	Fault      string `json:"fault,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Run        int    `json:"run"`
	Kind       string `json:"kind"`
	Step       int    `json:"step"`
	Detail     string `json:"detail"`
	Transcript string `json:"transcript"`
}

type evalOut struct {
	Stats    []eval.Stat   `json:"stats"`
	Failures []evalFailure `json:"failures"`
}

func MCP(version string) int {
	if err := newMCPServer(version).Run(context.Background(), &sdk.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	return 0
}

func newMCPServer(version string) *sdk.Server {
	srv := sdk.NewServer(&sdk.Implementation{Name: "mctop", Version: version}, &sdk.ServerOptions{Capabilities: &sdk.ServerCapabilities{}})
	open := true
	notes := func(title string) *sdk.ToolAnnotations {
		return &sdk.ToolAnnotations{Title: title, OpenWorldHint: &open}
	}
	sdk.AddTool(srv, &sdk.Tool{Name: "inspect", Annotations: notes("Inspect an MCP server"),
		Description: "Connect to an MCP server and list its tools, resources and prompts, with the server name and protocol version."}, inspectTool)
	sdk.AddTool(srv, &sdk.Tool{Name: "lint", Annotations: notes("Lint an MCP server for agents"),
		Description: "Score an MCP server's tool list out of 100 for how well agents can use it, with the token cost per agent turn and each finding's tool and fix. Needs no model or API key."}, lintTool)
	sdk.AddTool(srv, &sdk.Tool{Name: "check_auth", Annotations: notes("Check an MCP server's sign-in"),
		Description: "Read an OAuth-protected MCP server's sign-in metadata and return each check a client needs: registration (DCR or client ID metadata documents), PKCE, HTTPS endpoints, refresh tokens, RFC 9207 iss, and whether claude.ai can sign in. Each check has pass, warn or fail and a fix. Never registers a client or signs in."}, checkAuthTool)
	sdk.AddTool(srv, &sdk.Tool{Name: "call_tool", Annotations: notes("Call a tool on an MCP server"),
		Description: "Call one tool on an MCP server with arguments and return its text and structured result, and whether it reported an error."}, callTool)
	sdk.AddTool(srv, &sdk.Tool{Name: "run_spec", Annotations: notes("Run an MCP contract"),
		Description: "Run a spec YAML contract against the MCP server it names: expected tools, pinned schemas and asserted calls. Returns each check with pass or fail."}, runSpecTool)
	sdk.AddTool(srv, &sdk.Tool{Name: "fix", Annotations: notes("Improve an MCP server's tool descriptions"),
		Description: "Run the tasks in a tasks YAML file, have a model propose new tool names and descriptions from the failures, then rerun the tasks with them. Returns the patch, the pass rate before and after with 95% ranges, and accepted: true only when the after range is wholly above the before range. Does not change the server. Needs the model's API key in the environment."}, fixTool)
	sdk.AddTool(srv, &sdk.Tool{Name: "eval", Annotations: notes("Measure how often agents succeed"),
		Description: "Run real models on the tasks in a tasks YAML file against the MCP server it names, and return the pass rate per task and model with a 95% range, plus each failure's kind and transcript path. Needs the model's API key in the environment."}, evalTool)
	return srv
}

func connectTarget(ctx context.Context, in targetIn) (*mcpclient.Client, context.Context, context.CancelFunc, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	client, err := dial(ctx, in.Target, mcpclient.Options{Headers: in.Headers, SSE: in.SSE})
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}
	return client, ctx, cancel, nil
}

func inspectTool(ctx context.Context, _ *sdk.CallToolRequest, in targetIn) (*sdk.CallToolResult, inspectOut, error) {
	client, ctx, cancel, err := connectTarget(ctx, in)
	if err != nil {
		return nil, inspectOut{}, err
	}
	defer cancel()
	defer client.Close()

	out := inspectOut{Protocol: client.ProtocolVersion(), Tools: []entry{}, Resources: []entry{}, Prompts: []entry{}}
	out.Server, out.Version = client.Server()
	tools, err := client.Tools(ctx)
	if err != nil {
		return nil, inspectOut{}, err
	}
	for _, t := range tools {
		out.Tools = append(out.Tools, entry{t.Name, t.Description})
	}
	if client.HasResources() {
		resources, err := client.Resources(ctx)
		if err != nil {
			return nil, inspectOut{}, err
		}
		for _, r := range resources {
			out.Resources = append(out.Resources, entry{r.URI, r.Description})
		}
	}
	if client.HasPrompts() {
		prompts, err := client.Prompts(ctx)
		if err != nil {
			return nil, inspectOut{}, err
		}
		for _, p := range prompts {
			out.Prompts = append(out.Prompts, entry{p.Name, p.Description})
		}
	}
	return nil, out, nil
}

func lintTool(ctx context.Context, _ *sdk.CallToolRequest, in targetIn) (*sdk.CallToolResult, lintOut, error) {
	client, ctx, cancel, err := connectTarget(ctx, in)
	if err != nil {
		return nil, lintOut{}, err
	}
	defer cancel()
	defer client.Close()

	tools, err := client.Tools(ctx)
	if err != nil {
		return nil, lintOut{}, err
	}
	name, _ := client.Server()
	return nil, lintOut{Server: name, Report: lint.Lint(lint.Server{ProtocolVersion: client.ProtocolVersion(), Logging: client.HasLogging(), SSE: in.SSE, Tools: tools})}, nil
}

type authIn struct {
	URL string `json:"url" jsonschema:"the MCP server's http(s) URL"`
}

func checkAuthTool(ctx context.Context, _ *sdk.CallToolRequest, in authIn) (*sdk.CallToolResult, oauth.Report, error) {
	if !isHTTP(in.URL) {
		return nil, oauth.Report{}, fmt.Errorf("url must start with http:// or https://")
	}
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	d, err := oauth.Discover(ctx, in.URL, &http.Client{Timeout: dialTimeout})
	if err != nil {
		return nil, oauth.Report{}, err
	}
	return nil, oauth.Readiness(d), nil
}

func callTool(ctx context.Context, _ *sdk.CallToolRequest, in callIn) (*sdk.CallToolResult, callOut, error) {
	client, ctx, cancel, err := connectTarget(ctx, in.targetIn)
	if err != nil {
		return nil, callOut{}, err
	}
	defer cancel()
	defer client.Close()

	res, err := client.Call(ctx, in.Tool, in.Arguments)
	if err != nil {
		return nil, callOut{}, err
	}
	return nil, callOut{IsError: res.IsError, Text: mcpclient.RenderContent(res.Content), Structured: res.StructuredContent}, nil
}

func runSpecTool(ctx context.Context, _ *sdk.CallToolRequest, in specIn) (*sdk.CallToolResult, specOut, error) {
	s, err := spec.Load(in.Path)
	if err != nil {
		return nil, specOut{}, err
	}
	client, ctx, cancel, err := connectTarget(ctx, targetIn{Target: s.Server.Target(), Headers: s.Server.Headers, SSE: s.Server.SSE})
	if err != nil {
		return nil, specOut{}, err
	}
	defer cancel()
	defer client.Close()

	out := specOut{Results: spec.Run(ctx, client, s, func(ctx context.Context) (*mcpclient.Client, error) {
		return dial(ctx, s.Server.Target(), mcpclient.Options{Headers: s.Server.Headers, SSE: s.Server.SSE})
	})}
	for _, r := range out.Results {
		if r.Pass {
			out.Passed++
		} else {
			out.Failed++
		}
	}
	return nil, out, nil
}

func evalTool(ctx context.Context, _ *sdk.CallToolRequest, in evalIn) (*sdk.CallToolResult, evalOut, error) {
	if len(in.Models) == 0 {
		return nil, evalOut{}, fmt.Errorf("name at least one model, such as openai:gpt-4.1-mini")
	}
	if in.Runs > maxEvalRuns {
		return nil, evalOut{}, fmt.Errorf("runs is %d, at most %d per call keeps model spend bounded", in.Runs, maxEvalRuns)
	}
	suite, err := eval.Load(in.TasksPath)
	if err != nil {
		return nil, evalOut{}, err
	}
	if in.Runs > 0 {
		suite.Runs = in.Runs
	}
	if suite.Runs > maxEvalRuns {
		return nil, evalOut{}, fmt.Errorf("the tasks file asks for %d runs, at most %d per call keeps model spend bounded", suite.Runs, maxEvalRuns)
	}
	models, err := parseModels(in.Models)
	if err != nil {
		return nil, evalOut{}, err
	}
	var faults []eval.Fault
	if len(in.Chaos) > 0 {
		if faults, err = eval.ParseFaults(strings.Join(in.Chaos, ",")); err != nil {
			return nil, evalOut{}, err
		}
	}
	var modes []eval.Mode
	if len(in.Modes) > 0 {
		if modes, err = eval.ParseModes(strings.Join(in.Modes, ",")); err != nil {
			return nil, evalOut{}, err
		}
	}
	conds := conditions(faults, modes)
	if total := suite.Runs * len(conds); total > maxEvalRuns {
		return nil, evalOut{}, fmt.Errorf("%d runs under %d conditions is %d runs per task and model; at most %d per call keeps model spend bounded", suite.Runs, len(conds), total, maxEvalRuns)
	}
	runs, err := evaluate(ctx, suite, models, conds, io.Discard)
	if err != nil {
		return nil, evalOut{}, err
	}

	out := evalOut{Stats: eval.Summarize(runs, suite.Prices).Stats, Failures: []evalFailure{}}
	for _, r := range runs {
		if r.Pass {
			continue
		}
		f := evalFailure{Task: r.Task, Model: r.Model, Fault: string(r.Fault), Mode: string(r.Mode), Run: r.Index + 1}
		if r.Failure != nil {
			f.Kind, f.Step, f.Detail = string(r.Failure.Kind), r.Failure.Step, r.Failure.Detail
		}
		if path, err := eval.SaveTranscript(filepath.Join(filepath.Dir(in.TasksPath), defaultTranscriptDir), r); err == nil {
			f.Transcript, _ = filepath.Abs(path)
		}
		out.Failures = append(out.Failures, f)
	}
	return nil, out, nil
}

func fixTool(ctx context.Context, _ *sdk.CallToolRequest, in fixIn) (*sdk.CallToolResult, fix.Result, error) {
	if in.Model == "" {
		return nil, fix.Result{}, fmt.Errorf("name a model, such as openai:gpt-4.1-mini")
	}
	if in.Proposer == "" {
		in.Proposer = in.Model
	}
	writer, err := eval.ParseModel(in.Proposer)
	if err != nil {
		return nil, fix.Result{}, err
	}
	res, err := fixSuite(ctx, in.TasksPath, in.Model, writer, in.Runs, maxEvalRuns)
	return nil, res, err
}
