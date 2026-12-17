package db

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/audit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRuntimeAuditAlwaysIncludesDatabaseID(t *testing.T) {
	var output bytes.Buffer
	database, err := Open(Options{
		DataDir:     t.TempDir(),
		DatabaseID:  "lab",
		AuditLogger: audit.NewLogger(&output),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	database.Runtime().Audit(audit.Event{Action: audit.ActionCreateStudy})

	var record audit.Record
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(output.Bytes()), &record))
	assert.Equal(t, "lab", record.Detail["database_id"])
}
