package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const (
	proxyToken             = "proxy-managed"
	sessionCredentialsPath = "/run/codex-private/credentials.json"
	apiBase                = "https://api.openai.com:443"
	chatGPTBase            = "https://chatgpt.com:443"
)

type providerCredentials struct {
	Token   string
	Account string
	Mode    string
}

func installProviderCredentials(source string, input io.Reader, output io.Writer) error {
	credentials := providerCredentials{Mode: "upstream", Token: proxyToken}
	if source != "upstream" {
		var err error
		credentials, err = readHostCredentials(input)
		if err != nil {
			return err
		}
	} else if os.Getenv("CODEX_SBX_UPSTREAM_PROXY") == "" {
		return errors.New("proxy upstream ausente")
	}
	if err := writeSessionCredentials(credentials); err != nil {
		return err
	}
	_, err := io.WriteString(output, credentials.Mode+"\n")
	return err
}

func writeSessionCredentials(credentials providerCredentials) error {
	file, err := os.OpenFile(sessionCredentialsPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	writeErr := json.NewEncoder(file).Encode(credentials)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		return errors.New("não foi possível carregar a credencial privada do proxy")
	}
	return nil
}

func readHostCredentials(input io.Reader) (providerCredentials, error) {
	var auth struct {
		Mode   string `json:"auth_mode"`
		APIKey string `json:"OPENAI_API_KEY"`
		Tokens struct {
			Access  string `json:"access_token"`
			Account string `json:"account_id"`
		} `json:"tokens"`
	}
	decoder := json.NewDecoder(io.LimitReader(input, 256*1024))
	if err := decoder.Decode(&auth); err != nil {
		return providerCredentials{}, errors.New("arquivo de autenticação do Codex inválido")
	}
	var credentials providerCredentials
	switch {
	case auth.Mode == "apikey" || (auth.Mode == "" && auth.APIKey != ""):
		credentials = providerCredentials{Token: auth.APIKey, Mode: "api"}
	case auth.Mode == "chatgpt" || auth.Mode == "chatgptAuthTokens" || auth.Mode == "":
		if !validCredentialValue(auth.Tokens.Account) {
			break
		}
		credentials = providerCredentials{Token: auth.Tokens.Access, Account: auth.Tokens.Account, Mode: "chatgpt"}
	}
	if !validCredentialValue(credentials.Token) || credentials.Token == proxyToken {
		return providerCredentials{}, errors.New("o arquivo não contém uma chave de API ou uma sessão ChatGPT válida")
	}
	return credentials, nil
}

func validCredentialValue(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char <= ' ' || char >= 127 {
			return false
		}
	}
	return true
}

func loadSessionCredentials() (providerCredentials, error) {
	var credentials providerCredentials
	file, err := os.Open(sessionCredentialsPath)
	if err != nil {
		return credentials, err
	}
	defer file.Close()
	return credentials, json.NewDecoder(file).Decode(&credentials)
}

func (credentials providerCredentials) allowsRequest(request *http.Request) bool {
	origin := request.URL.Scheme + "://" + request.URL.Host
	base := "/v1"
	if credentials.Mode == "chatgpt" {
		base = "/backend-api/codex"
		if origin != chatGPTBase {
			return false
		}
	} else if origin != apiBase {
		return false
	}
	switch request.URL.EscapedPath() {
	case base + "/models":
		query, err := url.ParseQuery(request.URL.RawQuery)
		return request.Method == http.MethodGet && request.Header.Get("Upgrade") == "" &&
			err == nil && (request.URL.RawQuery == "" || (len(query) == 1 && len(query["client_version"]) == 1))
	case base + "/responses/compact":
		return request.URL.RawQuery == "" && request.Method == http.MethodPost && request.Header.Get("Upgrade") == ""
	case base + "/responses":
		if request.URL.RawQuery != "" {
			return false
		}
		return request.Method == http.MethodPost && request.Header.Get("Upgrade") == "" ||
			request.Method == http.MethodGet && strings.EqualFold(request.Header.Get("Upgrade"), "websocket")
	default:
		return false
	}
}

func usesProxyToken(r *http.Request) bool {
	return r.Header.Get("Authorization") == "Bearer "+proxyToken
}

func authorizeProviderRequest(request *http.Request, credentials providerCredentials) {
	for name := range request.Header {
		switch http.CanonicalHeaderKey(name) {
		case "Accept", "Accept-Encoding", "Content-Type", "User-Agent", "Originator",
			"Session_id", "Conversation_id", "Connection", "Upgrade", "Sec-Websocket-Key",
			"Sec-Websocket-Version", "Sec-Websocket-Protocol", "Sec-Websocket-Extensions",
			"Openai-Beta":
		default:
			request.Header.Del(name)
		}
	}
	request.Trailer = nil
	request.Header.Set("Authorization", "Bearer "+credentials.Token)
	if credentials.Account != "" {
		request.Header.Set("Chatgpt-Account-Id", credentials.Account)
	}
}
