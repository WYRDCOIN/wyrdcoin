package bot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestRegistryApplicationCommandDefinitions(t *testing.T) {
	registry := NewRegistry()
	registry.Register(NewBalanceCommand(&fakeBalanceClient{}, nil))
	registry.Register(NewSendCommand(&fakeSendClient{}, "https://wallet.example", nil))
	definitions, err := registry.applicationCommandDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	if len(definitions) != 2 || definitions[0].Name != "balance" || definitions[1].Name != "send" {
		t.Fatalf("definitions = %+v, want sorted balance and send", definitions)
	}
	wantOptions := []applicationCommandOption{
		{Type: 3, Name: "recipient", Description: "A WYRD account address or Discord user mention", Required: true},
		{Type: 3, Name: "amount", Description: "Amount of WYRD to send", Required: true},
	}
	if !reflect.DeepEqual(definitions[1].Options, wantOptions) {
		t.Errorf("send options = %+v, want %+v", definitions[1].Options, wantOptions)
	}
}

func TestRESTFetchesApplicationAndRegistersGuildCommands(t *testing.T) {
	oldBase := restBaseURL
	defer func() { restBaseURL = oldBase }()
	var registered []applicationCommandDefinition
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bot test-token" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/applications/@me":
			_, _ = w.Write([]byte(`{"id":"123456789012345678"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/applications/123456789012345678/guilds/987654321098765432/commands":
			if err := json.NewDecoder(r.Body).Decode(&registered); err != nil {
				t.Errorf("decode registrations: %v", err)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[]`))
		default:
			t.Errorf("unexpected Discord REST request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	restBaseURL = server.URL
	client := &restClient{token: "test-token", http: server.Client()}
	appID, err := client.fetchApplicationID(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if appID != "123456789012345678" {
		t.Fatalf("application ID = %q", appID)
	}
	defs := []applicationCommandDefinition{{Name: "balance", Description: "Check balance"}}
	if err := client.registerCommands(context.Background(), appID, "987654321098765432", defs); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(registered, defs) {
		t.Errorf("registered definitions = %+v, want %+v", registered, defs)
	}
}

func TestRESTRegisterGlobalCommands(t *testing.T) {
	oldBase := restBaseURL
	defer func() { restBaseURL = oldBase }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/applications/123456789012345678/commands" {
			t.Errorf("request = %s %s, want global command overwrite", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	restBaseURL = server.URL
	client := &restClient{token: "token", http: server.Client()}
	if err := client.registerCommands(context.Background(), "123456789012345678", "", nil); err != nil {
		t.Fatal(err)
	}
}
