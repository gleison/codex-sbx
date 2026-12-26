package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type credentialsContextKey struct{}

type proxy struct {
	authority       *certificateAuthority
	sendOrigins     map[string]bool
	forwarder       http.Handler
	loadCredentials func() (providerCredentials, error)
}

func newProxy(allowedOrigins []string, transport http.RoundTripper, loadCredentials func() (providerCredentials, error)) (*proxy, error) {
	authority, err := newCertificateAuthority()
	if err != nil {
		return nil, err
	}
	sendOrigins, err := parseSendOrigins(allowedOrigins)
	if err != nil {
		return nil, err
	}
	return &proxy{
		authority:       authority,
		sendOrigins:     sendOrigins,
		loadCredentials: loadCredentials,
		forwarder: &httputil.ReverseProxy{
			Transport:      transportWithResponseRequest(transport),
			Rewrite:        rewriteOutboundRequest,
			ModifyResponse: sanitizeProviderResponse,
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
				http.Error(w, "Destino indisponível pelo proxy do codex-sbx", http.StatusBadGateway)
			},
			ErrorLog: log.New(io.Discard, "", 0),
		},
	}, nil
}

func parseSendOrigins(allowedOrigins []string) (map[string]bool, error) {
	sendOrigins := make(map[string]bool)
	for _, entry := range allowedOrigins {
		origin, err := url.Parse(entry)
		if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") ||
			origin.User != nil || origin.RawQuery != "" || origin.ForceQuery ||
			origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") {
			return nil, errors.New("use uma origem HTTP ou HTTPS exata em --allow-send")
		}
		_, address, err := parseWebDestination(origin.Host, origin.Scheme)
		if err != nil {
			return nil, err
		}
		sendOrigins[origin.Scheme+"://"+address] = true
	}
	return sendOrigins, nil
}

func rewriteOutboundRequest(request *httputil.ProxyRequest) {
	outbound := request.Out
	outbound.Host = outbound.URL.Host
	outbound.Header.Del("Proxy-Authorization")
	if credentials, ok := request.In.Context().Value(credentialsContextKey{}).(providerCredentials); ok {
		authorizeProviderRequest(outbound, credentials)
	}
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.serveTunnel(w, r)
		return
	}
	if r.URL.Scheme != "http" || r.URL.User != nil || r.URL.Opaque != "" {
		http.Error(w, "O proxy espera uma URL HTTP absoluta ou um CONNECT HTTPS", http.StatusBadRequest)
		return
	}
	p.forwardRequest(w, r, "http", r.URL.Host, "")
}

func (p *proxy) forwardRequest(w http.ResponseWriter, r *http.Request, scheme, authority, tunnel string) {
	_, address, err := parseWebDestination(authority, scheme)
	if err != nil || (tunnel != "" && (tunnel != address || r.URL.IsAbs() || r.URL.Host != "")) ||
		r.Method == http.MethodConnect {
		http.Error(w, "Destino inválido para esta conexão", http.StatusBadRequest)
		return
	}

	r.URL.Scheme, r.URL.Host = scheme, address
	if usesProxyToken(r) {
		credentials, err := p.loadCredentials()
		if err != nil || !credentials.allowsRequest(r) {
			http.Error(w, "Requisição fora das rotas autenticadas do Codex", http.StatusForbidden)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), credentialsContextKey{}, credentials))
	} else if !p.sendOrigins[scheme+"://"+address] && !isBodylessRead(r) {
		w.Header().Set("Connection", "close")
		http.Error(w, "Envio bloqueado pela política de rede do codex-sbx", http.StatusForbidden)
		return
	}
	p.forwarder.ServeHTTP(w, r)
}

func isBodylessRead(request *http.Request) bool {
	return (request.Method == http.MethodGet || request.Method == http.MethodHead) &&
		request.ContentLength == 0 && len(request.TransferEncoding) == 0 &&
		len(request.Trailer) == 0 && request.Header.Get("Upgrade") == ""
}

func sanitizeProviderResponse(response *http.Response) error {
	if _, ok := response.Request.Context().Value(credentialsContextKey{}).(providerCredentials); !ok {
		return nil
	}
	for _, name := range []string{"Authorization", "Proxy-Authorization", "Chatgpt-Account-Id", "Set-Cookie", "Www-Authenticate"} {
		response.Header.Del(name)
	}
	if response.StatusCode == http.StatusSwitchingProtocols ||
		(response.StatusCode >= 200 && response.StatusCode < 300) {
		return nil
	}

	_ = response.Body.Close()
	message := "O provedor recusou a requisição autenticada. Confira a credencial no host.\n"
	response.Body = io.NopCloser(strings.NewReader(message))
	response.ContentLength = int64(len(message))
	response.TransferEncoding = nil
	response.Trailer = nil
	response.Header = http.Header{
		"Content-Type":   {"text/plain; charset=utf-8"},
		"Content-Length": {strconv.Itoa(len(message))},
	}
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		response.StatusCode = http.StatusBadGateway
	}
	return nil
}

func (p *proxy) serveTunnel(w http.ResponseWriter, r *http.Request) {
	host, address, err := parseWebDestination(r.URL.Host, "https")
	if err != nil || r.URL.Path != "" || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		http.Error(w, "CONNECT inválido", http.StatusBadRequest)
		return
	}
	cert, err := p.authority.issueServerCertificate(host)
	if err != nil {
		http.Error(w, "Falha ao iniciar HTTPS", http.StatusBadGateway)
		return
	}
	conn, buffer, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	if _, err := buffer.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		conn.Close()
		return
	}
	if err := buffer.Flush(); err != nil {
		conn.Close()
		return
	}
	tlsConn := tls.Server(&bufferedConnection{Conn: conn, reader: buffer.Reader}, &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"http/1.1"},
	})
	inner := newProxyHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.forwardRequest(w, r, "https", r.Host, address)
	}))
	_ = inner.Serve(&singleConnListener{conn: tlsConn, addr: conn.LocalAddr()})
}

type bufferedConnection struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConnection) Read(b []byte) (int, error) {
	return c.reader.Read(b)
}

type singleConnListener struct {
	conn net.Conn
	addr net.Addr
}

func (l *singleConnListener) Accept() (net.Conn, error) {
	if l.conn == nil {
		return nil, net.ErrClosed
	}
	conn := l.conn
	l.conn = nil
	return conn, nil
}

func (l *singleConnListener) Addr() net.Addr { return l.addr }
func (l *singleConnListener) Close() error   { return nil }

func newProxyHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    64 * 1024,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
}

func serveProxy(allowedOrigins []string) error {
	transport, err := newOutboundTransport(os.Getenv("CODEX_SBX_UPSTREAM_PROXY"), os.Getenv("CODEX_SBX_UPSTREAM_CA_B64"))
	if err != nil {
		return err
	}
	proxy, err := newProxy(allowedOrigins, transport, loadSessionCredentials)
	if err != nil {
		return err
	}
	listener, err := net.Listen("unix", proxySocketPath)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chmod(proxySocketPath, 0666); err != nil {
		return err
	}
	if err := os.WriteFile(proxyCAPath, proxy.authority.certificatePEM, 0644); err != nil {
		return err
	}
	return newProxyHTTPServer(proxy).Serve(listener)
}
