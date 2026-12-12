package cli

import (
	"fmt"
	"os"
	"strings"
)

type subcommand struct {
	name string
	desc string
}

var subcommands = []subcommand{
	{"auth", "check what a client needs to sign in"},
	{"call", "call one tool and print the result"},
	{"clients", "which MCP clients the server works in"},
	{"completion", "print a shell completion script"},
	{"eval", "run real agents on tasks and report pass rate"},
	{"fix", "propose clearer tool descriptions for eval tasks"},
	{"gen", "serve an OpenAPI spec as an MCP server"},
	{"guard", "proxy a server with a spend budget"},
	{"help", "show help"},
	{"lint", "score the tool list for agents"},
	{"login", "log in to an OAuth-protected server"},
	{"logout", "forget a server cached token"},
	{"ls", "list tools, resources, and prompts"},
	{"mcp", "serve mctop checks as MCP tools over stdio"},
	{"record", "browse a server and save calls as a spec"},
	{"tasks", "turn a session into eval tasks"},
	{"test", "run a contract against a server"},
	{"upgrade", "update mctop to the latest release"},
	{"version", "show version"},
	{"wait", "add a wait_for_event tool to a server"},
}

var completionShells = []string{"bash", "fish", "zsh"}

const completionUsage = "usage: mctop completion <bash|zsh|fish>"

func Completion(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, completionUsage)
		return 2
	}
	script, err := completionScript(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		fmt.Fprintln(os.Stderr, completionUsage)
		return 2
	}
	fmt.Fprint(os.Stdout, script)
	return 0
}

func completionScript(shell string) (string, error) {
	switch shell {
	case "bash":
		return bashCompletion(), nil
	case "zsh":
		return zshCompletion(), nil
	case "fish":
		return fishCompletion(), nil
	default:
		return "", fmt.Errorf("unknown shell %q", shell)
	}
}

func subcommandNames() string {
	names := make([]string, len(subcommands))
	for i, c := range subcommands {
		names[i] = c.name
	}
	return strings.Join(names, " ")
}

func bashCompletion() string {
	return fmt.Sprintf(`_mctop() {
    local cur prev words cword
    if declare -f _init_completion >/dev/null 2>&1; then
        _init_completion || return
    else
        cur="${COMP_WORDS[COMP_CWORD]}"
        prev="${COMP_WORDS[COMP_CWORD-1]}"
        words=("${COMP_WORDS[@]}")
        cword=$COMP_CWORD
    fi
    local commands="%s"
    local shells="%s"
    COMPREPLY=()
    if [[ $cword -eq 1 ]]; then
        COMPREPLY=( $(compgen -W "$commands --help --version -h -v" -- "$cur") )
        return 0
    fi
    if [[ ${words[1]} == "completion" && $cword -eq 2 ]]; then
        COMPREPLY=( $(compgen -W "$shells" -- "$cur") )
        return 0
    fi
}
complete -F _mctop mctop
`, subcommandNames(), strings.Join(completionShells, " "))
}

func zshCompletion() string {
	var b strings.Builder
	b.WriteString("#compdef mctop\n_mctop() {\n    local -a commands\n    commands=(\n")
	for _, c := range subcommands {
		fmt.Fprintf(&b, "        '%s:%s'\n", c.name, c.desc)
	}
	b.WriteString("    )\n")
	fmt.Fprintf(&b, "    if (( CURRENT == 2 )); then\n        _describe 'command' commands\n        compadd -- --help --version -h -v\n        return 0\n    fi\n")
	fmt.Fprintf(&b, "    if [[ ${words[2]} == completion && $CURRENT == 3 ]]; then\n        compadd -- %s\n        return 0\n    fi\n", strings.Join(completionShells, " "))
	b.WriteString("}\n")
	b.WriteString("if [ \"$funcstack[1]\" = \"_mctop\" ]; then\n    _mctop \"$@\"\nelse\n    compdef _mctop mctop\nfi\n")
	return b.String()
}

func fishCompletion() string {
	var b strings.Builder
	for _, c := range subcommands {
		fmt.Fprintf(&b, "complete -c mctop -f -n \"__fish_use_subcommand\" -a \"%s\" -d \"%s\"\n", c.name, c.desc)
	}
	b.WriteString("complete -c mctop -f -n \"__fish_use_subcommand\" -s h -l help -d \"show help\"\n")
	b.WriteString("complete -c mctop -f -n \"__fish_use_subcommand\" -s v -l version -d \"show version\"\n")
	for _, shell := range completionShells {
		fmt.Fprintf(&b, "complete -c mctop -f -n \"__fish_seen_subcommand_from completion\" -a \"%s\"\n", shell)
	}
	return b.String()
}
