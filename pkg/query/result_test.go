package query

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSampleValuesMarshalAsWireArray(t *testing.T) {
	data, err := json.Marshal(ChannelResult{
		ChannelID: 1, SampleCount: 2, DataType: "int16",
		Samples: Int16Values([]int16{3, 4}),
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"channel_id":1,"sample_count":2,"data_type":"int16","samples":[3,4]}`, string(data))
}
