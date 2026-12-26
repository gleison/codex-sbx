package main

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

func checkProxyReady() error {
	if _, err := os.Stat(proxyCAPath); err != nil {
		return errors.New("certificado do proxy indisponível")
	}
	proxyConnection, err := dialProxySocket()
	if err != nil {
		return errors.New("socket do proxy indisponível")
	}
	return proxyConnection.Close()
}

func dialProxySocket() (*net.UnixConn, error) {
	connection, err := net.DialTimeout("unix", proxySocketPath, 3*time.Second)
	if err != nil {
		return nil, err
	}
	return connection.(*net.UnixConn), nil
}

func runAgentWithProxy(args []string) error {
	if len(args) == 0 {
		return errors.New("comando do agente ausente")
	}
	if err := checkProxyReady(); err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	go acceptRelayConnections(listener)

	certificateBundle, err := createProxyCertificateBundle()
	if err != nil {
		return err
	}
	defer os.Remove(certificateBundle)

	command := exec.Command(args[0], args[1:]...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	command.Env = agentProxyEnvironment("http://"+listener.Addr().String(), certificateBundle)
	return runAgentProcess(command)
}

func createProxyCertificateBundle() (string, error) {
	proxyCA, err := os.ReadFile(proxyCAPath)
	if err != nil {
		return "", err
	}
	systemCAs, err := os.ReadFile("/etc/ssl/certs/ca-certificates.crt")
	if err != nil {
		return "", err
	}
	bundle, err := os.CreateTemp("/tmp", "codex-network-*.pem")
	if err != nil {
		return "", err
	}
	_, writeErr := bundle.Write(append(systemCAs, proxyCA...))
	closeErr := bundle.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(bundle.Name())
		return "", err
	}
	return bundle.Name(), nil
}

func agentProxyEnvironment(proxyURL, certificateBundle string) []string {
	environment := append(os.Environ(), "NO_PROXY=", "no_proxy=", "NODE_USE_ENV_PROXY=1", "CODEX_SBX_AGENT_TOKEN="+proxyToken)
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		environment = append(environment, name+"="+proxyURL)
	}
	for _, name := range []string{"SSL_CERT_FILE", "CURL_CA_BUNDLE", "REQUESTS_CA_BUNDLE", "NODE_EXTRA_CA_CERTS", "CODEX_CA_CERTIFICATE"} {
		environment = append(environment, name+"="+certificateBundle)
	}
	return environment
}

func runAgentProcess(command *exec.Cmd) error {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	if err := command.Start(); err != nil {
		return err
	}
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		for {
			select {
			case signal := <-signals:
				_ = command.Process.Signal(signal)
			case <-finished:
				return
			}
		}
	}()
	return command.Wait()
}

func acceptRelayConnections(listener net.Listener) {
	for {
		client, err := listener.Accept()
		if err != nil {
			return
		}
		go relayConnection(client)
	}
}

func relayConnection(client net.Conn) {
	defer client.Close()
	proxyConnection, err := dialProxySocket()
	if err != nil {
		return
	}
	defer proxyConnection.Close()
	requestFinished := make(chan struct{})
	go func() {
		defer close(requestFinished)
		_, _ = io.Copy(proxyConnection, client)
		_ = proxyConnection.CloseWrite()
	}()
	_, _ = io.Copy(client, proxyConnection)
	_ = client.Close()
	<-requestFinished
}
