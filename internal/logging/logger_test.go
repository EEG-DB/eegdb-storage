package logging

import (
	"bytes"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseLevel(t *testing.T) {
	assert.Equal(t, slog.LevelDebug, ParseLevel("debug"))
	assert.Equal(t, slog.LevelInfo, ParseLevel(""))
	assert.Equal(t, slog.LevelWarn, ParseLevel("WARN"))
	assert.Equal(t, slog.LevelError, ParseLevel("error"))
}

func TestInitAndSetLevel(t *testing.T) {
	Init(LogConfig{Level: slog.LevelInfo, Output: os.Stderr})
	SetLevel(slog.LevelDebug)
	assert.Equal(t, slog.LevelDebug, Level())
}

func TestLComponent(t *testing.T) {
	Init(LogConfig{Level: slog.LevelInfo, Output: os.Stderr})
	log := L("test.component")
	require.NotNil(t, log)
}

func TestTextLogIncludesMillisecondTimeAndLevel(t *testing.T) {
	var output bytes.Buffer
	Init(LogConfig{Level: slog.LevelInfo, Output: &output})

	L("main").Info("EEGDB starting")

	line := strings.TrimSpace(output.String())
	assert.Regexp(
		t,
		regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}(?:Z|[+-]\d{2}:\d{2}) INFO msg="EEGDB starting" log_id=[0-9a-f]+ component=main$`),
		line,
	)
	assert.NotContains(t, line, "time=")
	assert.NotContains(t, line, "level=")
}

func TestJSONLogRetainsTimeAndLevel(t *testing.T) {
	var output bytes.Buffer
	Init(LogConfig{Level: slog.LevelInfo, Format: "json", Output: &output})

	L("main").Info("EEGDB starting")

	line := output.String()
	assert.Regexp(t, regexp.MustCompile(`"time":"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}(?:Z|[+-]\d{2}:\d{2})"`), line)
	assert.Contains(t, line, `"level":"INFO"`)
	assert.Contains(t, line, `"msg":"EEGDB starting"`)
	assert.Contains(t, line, `"component":"main"`)
}
