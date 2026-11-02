package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStudyMetadataReturnsDetachedPublicState(t *testing.T) {
	study := &Study{
		StudyID:  "study-1",
		Channels: []ChannelDef{{ChannelID: 1}},
		Events:   []Event{{Code: "internal"}},
		SourceFile: &SourceFileMetadata{
			SourceURI: "device://session/source.edf",
		},
	}

	metadata := study.Metadata()

	assert.Equal(t, "study-1", metadata.StudyID)
	assert.Equal(t, "device://session/source.edf", metadata.SourceFile.SourceURI)
	assert.NotSame(t, &study.Channels[0], &metadata.Channels[0])
}
