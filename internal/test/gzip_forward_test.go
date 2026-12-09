package test

import (
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zmcp/odata-mcp/internal/client"
)

// An MCP client (e.g. Obot) sends "Accept-Encoding: gzip". Forwarded to the
// OData service, Go no longer un-gzips the answer and JSON parsing fails on
// the gzip magic byte 0x1f.
func TestForwardedAcceptEncodingDoesNotBreakJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := `{"d":{"results":[{"ID":"1"}]}}`
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			gz := gzip.NewWriter(w)
			gz.Write([]byte(body))
			gz.Close()
			return
		}
		w.Write([]byte(body))
	}))
	defer server.Close()

	headers := http.Header{}
	headers.Set("Accept-Encoding", "gzip, deflate, br")
	ctx := context.WithValue(context.Background(), client.HTTPHeadersContextKey, headers)

	c := client.NewODataClient(server.URL, false)
	_, err := c.GetEntitySet(ctx, "TestEntities", nil)
	require.NoError(t, err)
}
