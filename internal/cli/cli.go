package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
)

const dialTimeout = 30 * time.Second

const loginTimeout = 5 * time.Minute

func extractConn(args []string) (opts mcpclient.Options, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--sse":
			opts.SSE = true
			continue
		case "-H", "--header":
			if i+1 >= len(args) {
				return mcpclient.Options{}, nil, fmt.Errorf("%s needs a \"Name: value\" argument", arg)
			}
			name, value, ok := strings.Cut(args[i+1], ":")
			if !ok {
				return mcpclient.Options{}, nil, fmt.Errorf("header %q must be \"Name: value\"", args[i+1])
			}
			if opts.Headers == nil {
				opts.Headers = make(map[string]string)
			}
			opts.Headers[strings.TrimSpace(name)] = strings.TrimSpace(value)
			i++
		default:
			rest = append(rest, arg)
		}
	}
	return opts, rest, nil
}
