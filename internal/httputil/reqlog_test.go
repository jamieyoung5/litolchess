package httputil

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestWithRequestLog(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		want    int
	}{
		{"status written", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }, http.StatusTeapot},
		{"status never written", func(http.ResponseWriter, *http.Request) {}, http.StatusOK},
	} {
		core, logs := observer.New(zapcore.InfoLevel)
		rec := httptest.NewRecorder()

		WithRequestLog(zap.New(core), tc.handler)(rec, httptest.NewRequest(http.MethodGet, "/ws", nil))

		assert.Equal(t, tc.want, rec.Code, tc.name)
		require.Equal(t, 1, logs.Len(), tc.name)

		fields := logs.All()[0].ContextMap()
		assert.Equal(t, "GET", fields["method"], tc.name)
		assert.Equal(t, "/ws", fields["path"], tc.name)
		assert.EqualValues(t, tc.want, fields["status"], tc.name)
		assert.Contains(t, fields, "latency", tc.name)
	}
}
