package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestProxyRequests(t *testing.T) {
	received := make(chan string, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		received <- r.Method + " " + r.Host + " " + string(body)
		w.WriteHeader(http.StatusNoContent)
	})
	plain := httptest.NewServer(handler)
	defer plain.Close()
	secure := httptest.NewTLSServer(handler)
	defer secure.Close()

	out := secure.Client().Transport.(*http.Transport).Clone()
	out.TLSClientConfig.ServerName = "example.com"
	out.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		fixture := plain
		if strings.HasSuffix(address, ":443") {
			fixture = secure
		}
		return (&net.Dialer{}).DialContext(ctx, network, fixture.Listener.Addr().String())
	}
	proxy, err := newProxy([]string{"https://send.example.com", "http://send.example.com"}, out, loadSessionCredentials)
	if err != nil {
		t.Fatal(err)
	}
	client := newProxyTestClient(t, proxy)

	for _, scheme := range []string{"http", "https"} {
		for _, test := range []struct {
			method, host, body string
			chunked            bool
			status             int
		}{
			{"GET", "read.example.com", "", false, 204},
			{"HEAD", "read.example.com", "", false, 204},
			{"POST", "read.example.com", "fictício", false, 403},
			{"PUT", "read.example.com", "", false, 403},
			{"DELETE", "read.example.com", "", false, 403},
			{"GET", "read.example.com", "fictício", false, 403},
			{"GET", "read.example.com", "fictício", true, 403},
			{"HEAD", "read.example.com", "fictício", false, 403},
			{"POST", "send.example.com", "fictício", false, 204},
			{"POST", "send.example.com.other", "fictício", false, 403},
		} {
			t.Run(scheme+"/"+test.method+"/"+test.host+"/"+test.body, func(t *testing.T) {
				req, err := http.NewRequest(test.method, scheme+"://"+test.host+"/document", strings.NewReader(test.body))
				if err != nil {
					t.Fatal(err)
				}
				if test.chunked {
					req.ContentLength = -1
					req.TransferEncoding = []string{"chunked"}
				}
				response, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer response.Body.Close()
				if response.StatusCode != test.status {
					t.Fatalf("status %d, expected %d", response.StatusCode, test.status)
				}
				select {
				case got := <-received:
					port := ":80"
					if scheme == "https" {
						port = ":443"
					}
					if want := test.method + " " + test.host + port + " " + test.body; test.status != 204 || got != want {
						t.Fatalf("unexpected request received by fixture: %q", got)
					}
				default:
					if test.status == 204 {
						t.Fatal("fixture did not receive the request")
					}
				}
			})
		}
	}
}

func newProxyTestClient(t *testing.T, proxy *proxy) *http.Client {
	t.Helper()
	gateway := httptest.NewServer(proxy)
	t.Cleanup(gateway.Close)
	proxyURL, err := url.Parse(gateway.URL)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(proxy.authority.certificatePEM) {
		t.Fatal("invalid test CA")
	}
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy:           http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{RootCAs: roots},
		},
	}
	t.Cleanup(client.CloseIdleConnections)
	return client
}

func TestFilterNonPublicAddresses(t *testing.T) {
	for _, address := range []string{
		"0.1.2.3", "10.0.0.2", "100.100.100.200", "127.0.0.1", "169.254.169.254",
		"172.17.0.1", "192.168.0.1", "::", "::1", "::ffff:127.0.0.1", "64:ff9b::a00:1",
		"fc00::1", "fe80::1", "2002:a00:1::1",
	} {
		if isPublicAddress(netip.MustParseAddr(address)) {
			t.Errorf("address %s accepted", address)
		}
	}
	for _, address := range []string{"8.8.8.8", "::ffff:8.8.8.8", "2606:4700:4700::1111"} {
		if !isPublicAddress(netip.MustParseAddr(address)) {
			t.Errorf("public address %s rejected", address)
		}
	}
}
