package bridge

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zmcp/odata-mcp/internal/config"
)

// The lazy bridge must not contact the service on creation, must report a
// failing service as an error, and must retry until the service answers.
func TestLazyBridgeRetriesUntilServiceAnswers(t *testing.T) {
	var calls, fail atomic.Int32
	fail.Store(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if fail.Load() == 1 {
			http.Error(w, "Logon failed", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.Write([]byte(hangMetadata))
	}))
	defer srv.Close()

	b := NewLazyODataMCPBridge(&config.Config{ServiceURL: srv.URL, Timeout: 5, UniversalTool: true})
	if calls.Load() != 0 {
		t.Fatalf("lazy bridge contacted the service on creation")
	}

	err := b.EnsureInitialized()
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("want an error naming the 401, got: %v", err)
	}

	fail.Store(0)
	if err := b.EnsureInitialized(); err != nil {
		t.Fatalf("retry should succeed: %v", err)
	}
	before := calls.Load()
	if err := b.EnsureInitialized(); err != nil || calls.Load() != before {
		t.Fatalf("initialized bridge must not fetch again (err=%v)", err)
	}
}
