package blockchain

import (
	"context"
	"net/http"
	"testing"
	"time"
)

const testWorkRoot = "0000000000000000000000000000000000000000000000000000000000000000"
const testWork = "0000000000000000"

func TestGenerateWork(t *testing.T) {
	client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
		assertRPCRequest(t, r, map[string]string{"action": "work_generate", "hash": testWorkRoot})
		w.Write([]byte(`{"work":"0000000000000000"}`))
	})
	got, err := client.GenerateWork(context.Background(), testWorkRoot)
	if err != nil {
		t.Fatalf("GenerateWork() error = %v", err)
	}
	if got != testWork {
		t.Errorf("GenerateWork() = %q, want %q", got, testWork)
	}
}

func TestGenerateWorkErrors(t *testing.T) {
	t.Run("invalid root", func(t *testing.T) {
		client := newRPCFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected RPC request") })
		if _, err := client.GenerateWork(context.Background(), "bad-root"); err == nil {
			t.Fatal("GenerateWork() error = nil, want root validation error")
		}
	})
	t.Run("missing work", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
		if _, err := client.GenerateWork(context.Background(), testWorkRoot); err == nil {
			t.Fatal("GenerateWork() error = nil, want missing work error")
		}
	})
	t.Run("RPC error", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte(`{"error":"work generation unavailable"}`))
		})
		if _, err := client.GenerateWork(context.Background(), testWorkRoot); err == nil {
			t.Fatal("GenerateWork() error = nil, want RPC error")
		}
	})
	t.Run("timeout", func(t *testing.T) {
		original := WorkTimeout
		WorkTimeout = time.Nanosecond
		t.Cleanup(func() { WorkTimeout = original })
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(time.Millisecond)
			w.Write([]byte(`{"work":"0000000000000000"}`))
		})
		if _, err := client.GenerateWork(context.Background(), testWorkRoot); err == nil {
			t.Fatal("GenerateWork() error = nil, want timeout error")
		}
	})
	t.Run("invalid configured timeout", func(t *testing.T) {
		original := WorkTimeout
		WorkTimeout = 0
		t.Cleanup(func() { WorkTimeout = original })
		client := newRPCFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected RPC request") })
		if _, err := client.GenerateWork(context.Background(), testWorkRoot); err == nil {
			t.Fatal("GenerateWork() error = nil, want invalid timeout error")
		}
	})
}

func TestTransferWorkThreshold(t *testing.T) {
	for _, tc := range []struct{ response, want string }{
		{`{"network_minimum":"FFC0000000000000","network_receive_minimum":"f000000000000000"}`, "ffc0000000000000"},
		{`{}`, ""},
		{`{"network_minimum":"abc"}`, ""},
		{`{"network_minimum":"0000000000000000"}`, ""},
		{`{"network_minimum":"x000000000000000"}`, ""},
		{`{"error":"unsupported action"}`, ""},
	} {
		t.Run(tc.response, func(t *testing.T) {
			client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
				assertRPCRequest(t, r, map[string]string{"action": "active_difficulty"})
				w.Write([]byte(tc.response))
			})
			got, err := client.TransferWorkThreshold(context.Background())
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("TransferWorkThreshold() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestValidateWorkFormat(t *testing.T) {
	if err := ValidateWork(testWork); err != nil {
		t.Errorf("ValidateWork(%q) error = %v", testWork, err)
	}
	for _, invalid := range []string{"", "1234", "000000000000000g", "00000000000000000"} {
		if err := ValidateWork(invalid); err == nil {
			t.Errorf("ValidateWork(%q) error = nil, want validation error", invalid)
		}
	}
}

func TestValidateWorkRPC(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
			assertRPCRequest(t, r, map[string]string{"action": "work_validate", "hash": testWorkRoot, "work": testWork})
			w.Write([]byte(`{"valid":true}`))
		})
		got, err := client.ValidateWork(context.Background(), testWorkRoot, testWork)
		if err != nil || !got {
			t.Fatalf("ValidateWork() = %t, %v; want true, nil", got, err)
		}
	})
	t.Run("invalid work", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"valid":false}`)) })
		got, err := client.ValidateWork(context.Background(), testWorkRoot, testWork)
		if err != nil || got {
			t.Fatalf("ValidateWork() = %t, %v; want false, nil", got, err)
		}
	})
	t.Run("missing validity", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
		if _, err := client.ValidateWork(context.Background(), testWorkRoot, testWork); err == nil {
			t.Fatal("ValidateWork() error = nil, want missing valid error")
		}
	})
	t.Run("invalid inputs", func(t *testing.T) {
		client := newRPCFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected RPC request") })
		if _, err := client.ValidateWork(context.Background(), "bad-root", testWork); err == nil {
			t.Error("ValidateWork() error = nil for invalid root")
		}
		if _, err := client.ValidateWork(context.Background(), testWorkRoot, "bad-work"); err == nil {
			t.Error("ValidateWork() error = nil for invalid work")
		}
	})
}
