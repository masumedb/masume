// Package chatrun runs one reply of the AI chat: it opens the provider or the agent, builds
// the request and the tools, asks before a write, and reports everything as Event
// values on a channel.
package chatrun

import (
	"context"
	"os"

	"github.com/masumedb/masume/internal/acp"
	"github.com/masumedb/masume/internal/ai"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/mcp"
)

// The chat sends to a provider model or to a coding agent. An agent reaches the database
// through the MCP server of masume, so the profile it asks about must be one that server
// serves.

// mcpServerName is the name the agent knows the MCP server of masume by.
const mcpServerName = "masume"

// Source is the provider or the agent the chat sends to. An empty Agent sends to Provider.
type Source struct {
	Config   cfg.AiConfig
	Provider cfg.AiProviderID
	Agent    string
}

// FindAgent returns the agent the chat sends to, and false when it sends to a provider.
func (source Source) FindAgent() (cfg.AiAgentSettings, bool) {
	if source.Agent == "" {
		return cfg.AiAgentSettings{}, false
	}
	settings, held := source.Config.Agents[source.Agent]
	return settings, held
}

// Describe returns the agent or the provider and model the chat sends to.
func (source Source) Describe() string {
	if settings, held := source.FindAgent(); held {
		return settings.Name + " agent"
	}
	return ai.DescribeActiveModel(source.Config, source.Provider)
}

// DescribeProblem returns what to configure before the chat can ask, and an empty string
// where it can ask now.
func (source Source) DescribeProblem() string {
	settings, held := source.FindAgent()
	if !held {
		return ai.DescribeMissingSetting(source.Config, source.Provider)
	}
	return DescribeAgentProblem(settings)
}

// DescribeAgentProblem returns what stops this agent from answering.
func DescribeAgentProblem(settings cfg.AiAgentSettings) string {
	if settings.Command == "" {
		return "no command: set command under [ai.agents." + settings.Name +
			"] in the config file to the program that serves ACP on its standard input " +
			"and output."
	}
	if !cfg.FindsAgentCommand(settings) {
		return settings.Name + " is not installed: " + settings.Command +
			" is not on the PATH. Change the command of " + settings.Name +
			" in the settings, or install the program it runs."
	}
	return ""
}

// OpenResponder returns what answers the question, and what to close when the answer ends:
// a coding agent with the tools of the chat served to it, or a provider model with the tool
// loop of masume around it.
func (source Source) OpenResponder(cacheKey string, tools []mcp.Tool) (ai.Responder, func(), error) {
	settings, held := source.FindAgent()
	if !held {
		opened, err := ai.OpenModel(source.Config, source.Provider, cacheKey)
		if err != nil {
			return nil, nil, err
		}
		return ai.OpenResponder(
			opened, ai.ResolveMaxToolSteps(source.Config, source.Provider)), func() {}, nil
	}

	// The agent runs in a process of its own, so it reaches the tools of the chat over the
	// loopback address rather than through a server of its own.
	served, err := mcp.StartLocalServer(tools, acp.ClientVersion, ai.LogEvent)
	if err != nil {
		return nil, nil, err
	}
	server := acp.BuildHTTPMcpServer(
		mcpServerName, served.Address(), served.Token())
	return acp.Open(settings, []acp.McpServer{server}, resolveAgentDirectory(),
			listToolNames(tools)),
		func() { _ = served.Close() }, nil
}

// resolveAgentDirectory returns the working directory of the session, which ACP requires as
// an absolute path.
func resolveAgentDirectory() string {
	held, err := os.Getwd()
	if err != nil {
		return os.TempDir()
	}
	return held
}

// ResolveSteps returns the step limit of the tool loop of masume. An agent runs a loop of its
// own, so it has none here.
func (source Source) ResolveSteps() int {
	if _, held := source.FindAgent(); held {
		return 0
	}
	return ai.ResolveMaxToolSteps(source.Config, source.Provider)
}

// listToolNames returns the names of the tools masume serves.
func listToolNames(tools []mcp.Tool) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}

// buildToolSchemas returns the tool list in the form a provider reads.
func buildToolSchemas(tools []mcp.Tool) []ai.ToolSchema {
	schemas := make([]ai.ToolSchema, 0, len(tools))
	for _, tool := range tools {
		schemas = append(schemas, ai.ToolSchema{
			Name: tool.Name, Description: tool.Description, InputSchema: tool.InputSchema,
		})
	}
	return schemas
}

// callTool runs one tool of the chat for a provider, and returns its result as the JSON text
// a model reads.
func callTool(
	ctx context.Context, tools []mcp.Tool, name string, input map[string]any,
) string {
	for _, tool := range tools {
		if tool.Name != name {
			continue
		}
		answered, err := tool.Call(ctx, input)
		if err != nil {
			return ai.EncodeToolOutput(map[string]any{"error": err.Error()})
		}
		return ai.EncodeToolOutput(answered)
	}
	return ai.EncodeToolOutput(map[string]any{"error": "no tool named " + name})
}
