package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestProviderCredentialIsolation(t *testing.T) {
	api := providerCredentials{Mode: "api", Token: fixtureAPIKey}
	credentials, err := readHostCredentials(strings.NewReader(`{"auth_mode":"chatgpt","tokens":{"access_token":"` + fixtureChatToken + `","account_id":"fixture-account","refresh_token":"fixture-refresh"}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, target, token string
		credential          providerCredentials
		status              int
	}{
		{"api", "https://api.openai.com/v1/responses", proxyToken, api, 401},
		{"chatgpt", "https://chatgpt.com/backend-api/codex/responses", proxyToken, credentials, 200},
		{"wrong provider", "https://chatgpt.com/backend-api/codex/responses", proxyToken, api, 403},
		{"wrong route", "https://api.openai.com/v1/files", proxyToken, api, 403},
		{"encoded route", "https://api.openai.com/v1/%72esponses", proxyToken, api, 403},
		{"query", "https://api.openai.com/v1/responses?path=/v1/files", proxyToken, api, 403},
		{"wrong scheme", "http://api.openai.com/v1/responses", proxyToken, api, 403},
		{"other origin", "https://other.example.com/send", proxyToken, api, 403},
		{"ordinary send", "https://other.example.com/send", "", api, 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			loadCredentials := func() (providerCredentials, error) { return test.credential, nil }
			proxy, err := newProxy([]string{"https://other.example.com"}, providerFixtureTransport(t), loadCredentials)
			if err != nil {
				t.Fatal(err)
			}
			client := newProxyTestClient(t, proxy)
			request, err := http.NewRequest(http.MethodPost, test.target, strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			if test.token != "" {
				request.Header.Set("Authorization", "Bearer "+test.token)
				request.Header.Set("ChatGPT-Account-Id", "agent-account")
				request.Header.Set("X-Original-URL", "/v1/files")
			}
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != test.status {
				t.Fatalf("status %d, expected %d", response.StatusCode, test.status)
			}
			if test.token != "" && (strings.Contains(string(body), fixtureAPIKey) || strings.Contains(response.Header.Get("Set-Cookie"), fixtureChatToken)) {
				t.Error("provider response leaked authentication material")
			}
		})
	}
}

const (
	fixtureAPIKey    = "api-key-visible-only-to-provider"
	fixtureChatToken = "chat-token-visible-only-to-provider"
)

func providerFixtureTransport(t *testing.T) http.RoundTripper {
	t.Helper()
	return roundTripFunc(func(request *http.Request) (*http.Response, error) {
		auth := request.Header.Get("Authorization")
		account := request.Header.Get("Chatgpt-Account-Id")
		if request.Header.Get("X-Original-URL") != "" && request.URL.Host != "other.example.com:443" {
			t.Error("agent-controlled routing header reached the provider")
		}
		status := http.StatusOK
		body := "ok"
		switch request.URL.Host {
		case "api.openai.com:443":
			if auth != "Bearer "+fixtureAPIKey || account != "" {
				t.Error("API key or account header incorrect")
			}
			status = http.StatusUnauthorized
			body = fixtureAPIKey
		case "chatgpt.com:443":
			if auth != "Bearer "+fixtureChatToken || account != "fixture-account" {
				t.Error("ChatGPT token or account header incorrect")
			}
		case "other.example.com:443":
			if auth != "" || account != "" {
				t.Error("credential forwarded to an ordinary send origin")
			}
		default:
			t.Error("unexpected provider destination")
		}
		return &http.Response{
			Request: request, StatusCode: status, Body: io.NopCloser(strings.NewReader(body)),
			Header: http.Header{"Set-Cookie": {"auth=" + fixtureChatToken}},
		}, nil
	})
}
