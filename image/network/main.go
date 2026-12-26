package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

const (
	proxySocketPath = "/run/codex-network/proxy.sock"
	proxyCAPath     = "/run/codex-network/ca.pem"
)

func main() {
	err := run(os.Args[1:])
	if err == nil {
		return
	}
	var processError *exec.ExitError
	if errors.As(err, &processError) {
		if status, ok := processError.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			os.Exit(128 + int(status.Signal()))
		}
		os.Exit(processError.ExitCode())
	}
	fmt.Fprintln(os.Stderr, "Rede do codex-sbx:", err)
	os.Exit(1)
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("comando ausente")
	}
	switch args[0] {
	case "serve":
		return serveProxy(args[1:])
	case "credentials":
		if len(args) != 2 || (args[1] != "host" && args[1] != "upstream") {
			return errors.New("origem de credencial inválida")
		}
		return installProviderCredentials(args[1], os.Stdin, os.Stdout)
	case "check":
		return checkProxyReady()
	case "relay":
		return runAgentWithProxy(args[1:])
	default:
		return errors.New("comando desconhecido")
	}
}
