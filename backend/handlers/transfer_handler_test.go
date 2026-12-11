package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/blockchain"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/models"
	"github.com/wyrdcoin/backend/internal/services"
	"github.com/wyrdcoin/backend/middleware"
)

const handlerTransferRecipient = "wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3"

type transferHandlerService struct {
	userID         int64
	account        string
	request        services.TransferRequest
	template       *services.TransferTemplate
	transferID     string
	signature      string
	work           string
	hash           string
	err            error
	representative string
	changeID       string
	repTemplate    *services.RepresentativeChangeTemplate
	calls          int
}

func (f *transferHandlerService) PrepareTransfer(_ context.Context, userID int64, account string, request services.TransferRequest) (*services.TransferTemplate, error) {
	f.calls++
	f.userID, f.account, f.request = userID, account, request
	return f.template, f.err
}

func (f *transferHandlerService) SubmitPreparedTransfer(_ context.Context, userID int64, account, transferID, signature, work string) (string, error) {
	f.calls++
	f.userID, f.account, f.transferID, f.signature, f.work = userID, account, transferID, signature, work
	return f.hash, f.err
}

func (f *transferHandlerService) GetRepresentativeStatus(_ context.Context, userID int64, account string) (*services.RepresentativeStatus, error) {
	f.calls++
	f.userID, f.account = userID, account
	return &services.RepresentativeStatus{Open: true}, f.err
}

func (f *transferHandlerService) PrepareRepresentativeChange(_ context.Context, userID int64, account, representative string) (*services.RepresentativeChangeTemplate, error) {
	f.calls++
	f.userID, f.account, f.representative = userID, account, representative
	return f.repTemplate, f.err
}

func (f *transferHandlerService) SubmitRepresentativeChange(_ context.Context, userID int64, account, changeID, signature, work string) (string, error) {
	f.calls++
	f.userID, f.account, f.changeID, f.signature, f.work = userID, account, changeID, signature, work
	return f.hash, f.err
}

func transferHandlerRequest(t *testing.T, handler http.Handler, method, path, body string, authenticated, identity bool) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.SetPathValue("accountId", "nano_sender")
	if authenticated {
		store := auth.NewMemorySessionStore()
		session, err := store.Create(models.DiscordUser{DiscordID: "transfer-handler-user"}, time.Hour)
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: session.SessionToken})
		if identity {
			next := handler
			handler = middleware.RequireAuth(store, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r = r.WithContext(WithWalletUserID(r.Context(), 42))
				next.ServeHTTP(w, r)
			}))
		} else {
			handler = middleware.RequireAuth(store, handler)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestSendRequestEventsRouteAndMethod(t *testing.T) {
	tracker := services.NewSendRequestTracker()
	handler := NewTransferHandler(nil)
	handler.SendRequests = tracker
	mux := http.NewServeMux()
	mux.HandleFunc("/send-requests/{sendRequestID}/events", handler.SendRequestEvents)

	bad := httptest.NewRecorder()
	mux.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/send-requests/route_123/events", nil))
	if bad.Code != http.StatusMethodNotAllowed || bad.Header().Get("Allow") != http.MethodGet {
		t.Fatalf("POST status/Allow = %d/%q", bad.Code, bad.Header().Get("Allow"))
	}

	response := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/send-requests/route_123/events", nil))
		response <- r
	}()
	deadline := time.Now().Add(time.Second)
	for {
		tracker.Finish("route_123", "submitted")
		select {
		case r := <-response:
			if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "event: submitted\ndata:") {
				t.Fatalf("SSE response = %d %q", r.Code, r.Body.String())
			}
			return
		default:
			if time.Now().After(deadline) {
				t.Fatal("watcher did not complete")
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func TestTransferHandlerPrepareReturnsUnsignedTemplate(t *testing.T) {
	template := &services.TransferTemplate{TransferID: "opaque-id", WorkRoot: "frontier", Block: blockchain.Block{Account: "nano_sender", Balance: "60", LinkAsAccount: handlerTransferRecipient}}
	service := &transferHandlerService{template: template}
	handler := http.HandlerFunc(NewTransferHandler(service).Prepare)
	body := `{"recipient":"` + handlerTransferRecipient + `","amount":"40"}`
	recorder := transferHandlerRequest(t, handler, http.MethodPost, "/wallet/nano_sender/transfer/prepare", body, true, true)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s; want 200", recorder.Code, recorder.Body.String())
	}
	if service.calls != 1 || service.userID != 42 || service.account != "nano_sender" || service.request.Recipient != handlerTransferRecipient || service.request.Amount != "40" {
		t.Errorf("prepare service call = %+v", service)
	}
	if strings.Contains(recorder.Body.String(), `"signature"`) || strings.Contains(recorder.Body.String(), `"work"`) {
		t.Errorf("template should not include signature or work: %s", recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"transfer_id":"opaque-id"`) || !strings.Contains(recorder.Body.String(), `"work_root":"frontier"`) {
		t.Errorf("template response = %s", recorder.Body.String())
	}
}

func TestTransferHandlerSubmitsPreparedIntent(t *testing.T) {
	service := &transferHandlerService{hash: "block-hash"}
	handler := http.HandlerFunc(NewTransferHandler(service).Transfer)
	body := `{"transfer_id":"opaque-id","signature":"signature","work":"0000000000000000","send_request_id":"req_123"}`
	recorder := transferHandlerRequest(t, handler, http.MethodPost, "/wallet/nano_sender/transfer", body, true, true)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s; want 200", recorder.Code, recorder.Body.String())
	}
	if service.calls != 1 || service.userID != 42 || service.account != "nano_sender" || service.transferID != "opaque-id" || service.signature != "signature" || service.work != "0000000000000000" {
		t.Errorf("submit service call = %+v", service)
	}
	if !strings.Contains(recorder.Body.String(), `"hash":"block-hash"`) {
		t.Errorf("submit response = %s", recorder.Body.String())
	}
}

func TestRepresentativeChangeHandlerPreparesAndSubmitsClientSignedBlock(t *testing.T) {
	template := &services.RepresentativeChangeTemplate{
		ChangeID: "opaque-change-id", Representative: handlerTransferRecipient,
		Block: blockchain.Block{Type: "state", Subtype: "change", Account: "nano_sender", Representative: handlerTransferRecipient},
	}
	service := &transferHandlerService{repTemplate: template, hash: "representative-hash"}
	handler := NewTransferHandler(service)
	prepare := transferHandlerRequest(t, http.HandlerFunc(handler.PrepareRepresentativeChange), http.MethodPost,
		"/wallet/nano_sender/representative/prepare", `{"representative":"`+handlerTransferRecipient+`"}`, true, true)
	if prepare.Code != http.StatusOK || service.calls != 1 || service.userID != 42 || service.account != "nano_sender" || service.representative != handlerTransferRecipient {
		t.Fatalf("prepare status=%d calls=%d args user=%d account=%q representative=%q body=%s", prepare.Code, service.calls, service.userID, service.account, service.representative, prepare.Body.String())
	}
	if !strings.Contains(prepare.Body.String(), `"change_id":"opaque-change-id"`) || strings.Contains(prepare.Body.String(), `"signature"`) {
		t.Fatalf("prepare response should contain only an unsigned template: %s", prepare.Body.String())
	}

	submit := transferHandlerRequest(t, http.HandlerFunc(handler.ChangeRepresentative), http.MethodPost,
		"/wallet/nano_sender/representative", `{"change_id":"opaque-change-id","signature":"sig","work":"work"}`, true, true)
	if submit.Code != http.StatusOK || service.calls != 2 || service.userID != 42 || service.account != "nano_sender" || service.changeID != "opaque-change-id" || service.signature != "sig" || service.work != "work" {
		t.Fatalf("submit status=%d calls=%d args=%+v body=%s", submit.Code, service.calls, service, submit.Body.String())
	}
	if !strings.Contains(submit.Body.String(), `"hash":"representative-hash"`) {
		t.Errorf("submit response = %s", submit.Body.String())
	}
}

func TestRepresentativeChangeHandlerValidatesInputAndMapsIntentConflicts(t *testing.T) {
	for _, tc := range []struct {
		name, method, body string
		status             int
		err                error
	}{
		{"wrong method", http.MethodGet, `{}`, http.StatusMethodNotAllowed, nil},
		{"malformed JSON", http.MethodPost, `{`, http.StatusBadRequest, nil},
		{"unknown key", http.MethodPost, `{"representative":"` + handlerTransferRecipient + `","private_key":"secret"}`, http.StatusBadRequest, nil},
		{"missing representative", http.MethodPost, `{}`, http.StatusBadRequest, nil},
		{"invalid representative", http.MethodPost, `{"representative":"nano_invalid"}`, http.StatusBadRequest, nil},
		{"unowned account", http.MethodPost, `{"representative":"` + handlerTransferRecipient + `"}`, http.StatusNotFound, services.ErrRepresentativeChangeAccountNotOwned},
		{"unchanged representative", http.MethodPost, `{"representative":"` + handlerTransferRecipient + `"}`, http.StatusBadRequest, services.ErrRepresentativeUnchanged},
		{"stale intent", http.MethodPost, `{"change_id":"id","signature":"sig","work":"work"}`, http.StatusConflict, services.ErrRepresentativeChangeIntentUnavailable},
		{"invalid intent submission", http.MethodPost, `{"change_id":"id","signature":"sig","work":"work"}`, http.StatusBadRequest, services.ErrInvalidRepresentativeChangeSubmission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &transferHandlerService{err: tc.err}
			handler := NewTransferHandler(service)
			endpoint := handler.PrepareRepresentativeChange
			path := "/wallet/nano_sender/representative/prepare"
			if strings.Contains(tc.name, "intent") {
				endpoint = handler.ChangeRepresentative
				path = "/wallet/nano_sender/representative"
			}
			recorder := transferHandlerRequest(t, http.HandlerFunc(endpoint), tc.method, path, tc.body, true, true)
			if recorder.Code != tc.status {
				t.Errorf("status = %d, body=%s; want %d", recorder.Code, recorder.Body.String(), tc.status)
			}
		})
	}
}

func TestTransferHandlerRejectsInvalidRequests(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body            string
		status                              int
		configured, authenticated, identity bool
	}{
		{"prepare wrong method", http.MethodGet, "/wallet/nano_sender/transfer/prepare", "", http.StatusMethodNotAllowed, true, true, true},
		{"submit wrong method", http.MethodGet, "/wallet/nano_sender/transfer", "", http.StatusMethodNotAllowed, true, true, true},
		{"unauthenticated", http.MethodPost, "/wallet/nano_sender/transfer/prepare", `{}`, http.StatusUnauthorized, true, false, false},
		{"missing user ID", http.MethodPost, "/wallet/nano_sender/transfer/prepare", `{}`, http.StatusUnauthorized, true, true, false},
		{"unconfigured", http.MethodPost, "/wallet/nano_sender/transfer/prepare", `{"recipient":"` + handlerTransferRecipient + `","amount":"1"}`, http.StatusInternalServerError, false, true, true},
		{"malformed JSON", http.MethodPost, "/wallet/nano_sender/transfer/prepare", `{`, http.StatusBadRequest, true, true, true},
		{"extra JSON value", http.MethodPost, "/wallet/nano_sender/transfer/prepare", `{"recipient":"` + handlerTransferRecipient + `","amount":"1"}{}`, http.StatusBadRequest, true, true, true},
		{"unknown private key", http.MethodPost, "/wallet/nano_sender/transfer/prepare", `{"recipient":"` + handlerTransferRecipient + `","amount":"1","private_key":"secret"}`, http.StatusBadRequest, true, true, true},
		{"missing recipient", http.MethodPost, "/wallet/nano_sender/transfer/prepare", `{"amount":"1"}`, http.StatusBadRequest, true, true, true},
		{"invalid amount", http.MethodPost, "/wallet/nano_sender/transfer/prepare", `{"recipient":"` + handlerTransferRecipient + `","amount":"1.2"}`, http.StatusBadRequest, true, true, true},
		{"invalid recipient", http.MethodPost, "/wallet/nano_sender/transfer/prepare", `{"recipient":"nano_invalid","amount":"1"}`, http.StatusBadRequest, true, true, true},
		{"oversized body", http.MethodPost, "/wallet/nano_sender/transfer/prepare", strings.Repeat(" ", maxTransferRequestBytes+1), http.StatusRequestEntityTooLarge, true, true, true},
		{"missing submit signature/work", http.MethodPost, "/wallet/nano_sender/transfer", `{"transfer_id":"opaque-id"}`, http.StatusBadRequest, true, true, true},
		{"invalid send request ID", http.MethodPost, "/wallet/nano_sender/transfer", `{"transfer_id":"opaque-id","signature":"sig","work":"work","send_request_id":"bad id"}`, http.StatusBadRequest, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var service *transferHandlerService
			if tc.configured {
				service = &transferHandlerService{}
				if tc.name == "invalid amount" {
					service.err = errors.New("amount must be a positive integer in raw Nano units")
				}
			} else {
				service = &transferHandlerService{}
			}
			h := NewTransferHandler(service)
			var endpoint http.HandlerFunc
			if strings.HasSuffix(tc.path, "/prepare") {
				endpoint = h.Prepare
			} else {
				endpoint = h.Transfer
			}
			recorder := transferHandlerRequest(t, endpoint, tc.method, tc.path, tc.body, tc.authenticated, tc.identity)
			if recorder.Code != tc.status {
				t.Errorf("status = %d, body=%s; want %d", recorder.Code, recorder.Body.String(), tc.status)
			}
			if service != nil && service.calls != 0 && tc.name != "invalid amount" && tc.name != "unconfigured" {
				t.Errorf("invalid request called service %d times", service.calls)
			}
		})
	}
}

func TestTransferHandlerPrepareReportsUnfundedSender(t *testing.T) {
	service := &transferHandlerService{err: services.ErrSenderUnopened}
	handler := http.HandlerFunc(NewTransferHandler(service).Prepare)
	body := `{"recipient":"wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3","amount":"1"}`
	recorder := transferHandlerRequest(t, handler, http.MethodPost, "/wallet/nano_sender/transfer/prepare", body, true, true)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), services.ErrSenderUnopened.Error()) {
		t.Fatalf("status = %d, body=%s; want specific unfunded sender error", recorder.Code, recorder.Body.String())
	}
}

func TestTransferHandlerMapsServiceErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"invalid recipient", errors.New("invalid recipient: checksum mismatch"), http.StatusBadRequest},
		{"insufficient balance", errors.New("insufficient balance"), http.StatusBadRequest},
		{"stale intent", errors.New("transfer intent is stale; account frontier changed"), http.StatusBadRequest},
		{"unavailable intent", services.ErrTransferIntentUnavailable, http.StatusConflict},
		{"node failure", errors.New("node unavailable"), http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &transferHandlerService{err: tc.err}
			handler := http.HandlerFunc(NewTransferHandler(service).Transfer)
			body := `{"transfer_id":"opaque-id","signature":"signature","work":"work"}`
			recorder := transferHandlerRequest(t, handler, http.MethodPost, "/wallet/nano_sender/transfer", body, true, true)
			if recorder.Code != tc.status {
				t.Errorf("status = %d, body=%s; want %d", recorder.Code, recorder.Body.String(), tc.status)
			}
			if tc.status == http.StatusInternalServerError && strings.Contains(recorder.Body.String(), tc.err.Error()) {
				t.Errorf("internal error leaked: %s", recorder.Body.String())
			}
			var response apperrors.Response
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Errorf("decode error response: %v", err)
			}
		})
	}
}
