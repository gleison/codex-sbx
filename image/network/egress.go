package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

func newOutboundTransport(upstreamURL, upstreamCA string) (http.RoundTripper, error) {
	direct := http.DefaultTransport.(*http.Transport).Clone()
	direct.Proxy = nil
	direct.DialContext = dialPublicDestination
	direct.ResponseHeaderTimeout = 3 * time.Minute

	if upstreamURL == "" {
		return direct, nil
	}
	address, err := url.Parse(upstreamURL)
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") ||
		address.Hostname() == "" || address.User != nil || address.RawQuery != "" ||
		address.ForceQuery || address.Fragment != "" || (address.Path != "" && address.Path != "/") {
		return nil, errors.New("CODEX_SBX_UPSTREAM_PROXY deve ser uma URL de proxy HTTP ou HTTPS sem credenciais")
	}
	chained := direct.Clone()
	chained.Proxy = http.ProxyURL(address)
	chained.DialContext = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	if upstreamCA != "" {
		tlsConfig, err := upstreamTLSConfig(upstreamCA)
		if err != nil {
			return nil, err
		}
		chained.TLSClientConfig = tlsConfig
	}
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if _, ok := r.Context().Value(credentialsContextKey{}).(providerCredentials); ok {
			return chained.RoundTrip(r)
		}
		return direct.RoundTrip(r)
	}), nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func upstreamTLSConfig(encodedCA string) (*tls.Config, error) {
	certificatePEM, err := base64.StdEncoding.DecodeString(encodedCA)
	if err != nil {
		return nil, errors.New("certificado do proxy upstream inválido")
	}
	trustedRoots, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	if !trustedRoots.AppendCertsFromPEM(certificatePEM) {
		return nil, errors.New("certificado do proxy upstream inválido")
	}
	return &tls.Config{RootCAs: trustedRoots, MinVersion: tls.VersionTLS12}, nil
}

func transportWithResponseRequest(transport http.RoundTripper) http.RoundTripper {
	return roundTripFunc(func(request *http.Request) (*http.Response, error) {
		response, err := transport.RoundTrip(request)
		if response != nil {
			response.Request = request
		}
		return response, err
	})
}

var (
	globalUnicastIPv6     = netip.MustParsePrefix("2000::/3")
	reservedAddressRanges = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

func isPublicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && !globalUnicastIPv6.Contains(ip) {
		return false
	}
	for _, prefix := range reservedAddressRanges {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func resolvePublicIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		if !isPublicAddress(ip) {
			return nil, errors.New("endereço fora da web pública")
		}
		return []netip.Addr{ip.Unmap()}, nil
	}

	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host+".")
	if err != nil {
		return nil, err
	}
	var public []netip.Addr
	for _, ip := range addresses {
		if isPublicAddress(ip) {
			public = append(public, ip.Unmap())
		}
	}
	if len(public) == 0 {
		return nil, errors.New("destino sem endereço público")
	}
	return public, nil
}

func dialPublicDestination(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ips, err := resolvePublicIPs(ctx, host)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 2 * time.Second}
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("destino público indisponível")
}

func parseWebDestination(authority, scheme string) (string, string, error) {
	port := "80"
	if scheme == "https" {
		port = "443"
	}
	host, suppliedPort, err := net.SplitHostPort(authority)
	if err == nil && suppliedPort != port {
		return "", "", errors.New("porta fora da política")
	}
	if err != nil {
		host = authority
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			host = host[1 : len(host)-1]
		}
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if ip, err := netip.ParseAddr(host); err == nil && ip.Zone() == "" {
		return ip.String(), net.JoinHostPort(ip.String(), port), nil
	}
	if !strings.Contains(host, ".") || len(host) > 253 {
		return "", "", errors.New("nome de destino inválido")
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", "", errors.New("nome de destino inválido")
		}
		for _, char := range label {
			if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
				return "", "", errors.New("nome de destino inválido")
			}
		}
	}
	return host, net.JoinHostPort(host, port), nil
}
