package audit

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"
)

// Logger encodes audit records as JSONL to an injected output.
type Logger struct {
	output       io.Writer
	logID        string
	errorHandler func(error)
	mu           sync.Mutex
}

// SetErrorHandler installs a callback for encoding or write failures.
func (l *Logger) SetErrorHandler(handler func(error)) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.errorHandler = handler
	l.mu.Unlock()
}

func (l *Logger) reportError(err error) {
	l.mu.Lock()
	handler := l.errorHandler
	l.mu.Unlock()
	if handler != nil {
		handler(err)
	}
}

// Action is a stable, protocol-independent operation name.
type Action string

const (
	ActionCreateStudy        Action = "create_study"
	ActionUpdateStudy        Action = "update_study"
	ActionDeleteStudy        Action = "delete_study"
	ActionListStudies        Action = "list_studies"
	ActionGetStudy           Action = "get_study"
	ActionSearchStudies      Action = "search_studies"
	ActionQueryChannel       Action = "query_channel"
	ActionQueryChannels      Action = "query_channels"
	ActionQueryEvents        Action = "query_events"
	ActionWriteEvents        Action = "write_events"
	ActionReplaceEvents      Action = "replace_events"
	ActionWriteSamples       Action = "write_samples"
	ActionFlushStudy         Action = "flush_study"
	ActionCompactStudy       Action = "compact_study"
	ActionQueryTrials        Action = "query_trials"
	ActionQueryEpochs        Action = "query_epochs"
	ActionQueryERP           Action = "query_erp"
	ActionQueryPSD           Action = "query_psd"
	ActionQueryQuality       Action = "query_quality"
	ActionQueryQualityScore  Action = "query_quality_score"
	ActionQueryQualityScores Action = "query_quality_scores"
	ActionExportArrow        Action = "export_arrow"
	ActionExportEDF          Action = "export_edf"
	ActionImportEDF          Action = "import_edf"
	ActionAddQuality         Action = "quality_annotation_add"
	ActionUpdateQuality      Action = "quality_annotation_update"
	ActionDeleteQuality      Action = "quality_annotation_delete"
	ActionScanQuality        Action = "quality_scan"
	ActionRetentionDelete    Action = "retention_delete"
	ActionLoginSuccess       Action = "account_login_success"
	ActionLoginFailure       Action = "account_login_failure"
	ActionCreateUser         Action = "account_create"
	ActionDisableUser        Action = "account_disable"
	ActionEnableUser         Action = "account_enable"
	ActionResetPassword      Action = "account_password_reset"
	ActionGrantPermission    Action = "account_permission_grant"
	ActionRevokePermission   Action = "account_permission_revoke"
	ActionRotateSigningKey   Action = "account_signing_key_rotate"
	ActionChangeRole         Action = "account_role_change"
	ActionRevokeSession      Action = "account_session_revoke"
	ActionProcessAdminAccess Action = "process_admin_access"
)

// Event is the operation data supplied by application and transport callers.
type Event struct {
	Action  Action
	StudyID string
	Detail  map[string]interface{}
}

// Record is one audit log entry.
type Record struct {
	Time   time.Time              `json:"time"`
	LogID  string                 `json:"log_id"`
	Action Action                 `json:"action"`
	Study  string                 `json:"study_id,omitempty"`
	Detail map[string]interface{} `json:"detail,omitempty"`
}

// NewLogger creates an audit encoder writing to output.
func NewLogger(output io.Writer) *Logger {
	return NewLoggerWithLogID(output, newLogID())
}

// NewLoggerWithLogID creates an audit encoder correlated with a process log ID.
func NewLoggerWithLogID(output io.Writer, logID string) *Logger {
	return &Logger{output: output, logID: logID}
}

// Log appends one event as an audit record.
func (l *Logger) Log(event Event) {
	if l == nil || l.output == nil {
		return
	}
	rec := Record{
		Time:   time.Now().UTC(),
		LogID:  l.logID,
		Action: event.Action,
		Study:  event.StudyID,
		Detail: event.Detail,
	}
	data, err := json.Marshal(rec)
	if err != nil {
		l.reportError(fmt.Errorf("encode audit record: %w", err))
		return
	}
	l.mu.Lock()
	_, err = l.output.Write(append(data, '\n'))
	l.mu.Unlock()
	if err != nil {
		l.reportError(fmt.Errorf("write audit record: %w", err))
	}
}

func newLogID() string {
	var data [8]byte
	if _, err := rand.Read(data[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(data[:])
}
