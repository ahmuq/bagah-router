package chat

import (
	"net/http"
	"testing"
)

func TestGetClientForConnection_PoolsAndReusesClient(t *testing.T) {
	h := &ChatHandler{
		Client: &http.Client{},
	}

	connData := &ConnectionData{
		ConnectionProxyEnabled: true,
		ConnectionProxyURL:     "http://127.0.0.1:8888",
	}

	client1, err1 := h.getClientForConnection(connData)
	if err1 != nil {
		t.Fatalf("first client: %v", err1)
	}
	if client1 == nil {
		t.Fatal("expected non-nil client")
	}

	client2, err2 := h.getClientForConnection(connData)
	if err2 != nil {
		t.Fatalf("second client: %v", err2)
	}
	if client1 != client2 {
		t.Errorf("expected client instance to be reused and identical (pooled), but got different pointers")
	}

	// Transport identity is the pool-sharing assertion: the same cached
	// client hands back the same transport (and its idle sockets). Compared
	// through the RoundTripper interface because the router's own wrappers
	// may sit in front of the transport.
	if client1.Transport != client2.Transport {
		t.Errorf("expected one shared transport (connection pool), but got different transports")
	}
}
