package main

import (
	"os"
	"runtime/debug"

	"github.com/aloki-alok/mctop/internal/cli"
)

var version = "0.0.0-dev"

func main() {
	os.Exit(cli.Main(resolveVersion(), os.Args[1:], os.Stdout, os.Stderr))
}

func resolveVersion() string {
	if version != "0.0.0-dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}
