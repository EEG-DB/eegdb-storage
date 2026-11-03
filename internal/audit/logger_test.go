package audit

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoggerWritesJSONLToInjectedOutput(t *testing.T) {
	var output bytes.Buffer
	logger := NewLogger(&output)

	logger.Log(Event{Action: "read", StudyID: "study-1", Detail: map[string]interface{}{"request_id": "request-1"}})

	require.Contains(t, output.String(), `"action":"read"`)
	require.Contains(t, output.String(), `"study_id":"study-1"`)
	require.Contains(t, output.String(), `"log_id":"`)
	require.Contains(t, output.String(), `"request_id":"request-1"`)
	require.Equal(t, byte('\n'), output.Bytes()[output.Len()-1])
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestLoggerReportsWriteFailure(t *testing.T) {
	logger := NewLogger(failingWriter{})
	var reported error
	logger.SetErrorHandler(func(err error) { reported = err })
	logger.Log(Event{Action: "read"})
	require.ErrorContains(t, reported, "disk full")
}

func TestNilLoggerIsNoOp(t *testing.T) {
	var logger *Logger
	require.NotPanics(t, func() {
		logger.Log(Event{Action: "read", StudyID: "study-1"})
	})
}
