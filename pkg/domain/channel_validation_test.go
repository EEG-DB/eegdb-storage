package domain

import (
	"math"
	"strings"
	"testing"
)

func TestNormalizeChannelDefinitionsDefaultsInt16(t *testing.T) {
	channels, err := NormalizeChannelDefinitions([]ChannelDef{{ChannelID: 3, SampleRate: 256}})
	if err != nil {
		t.Fatalf("NormalizeChannelDefinitions: %v", err)
	}
	if channels[0].DataType != DataTypeADC_RAW_INT16 {
		t.Fatalf("data type = %d, want int16", channels[0].DataType)
	}
}

func TestValidateChannelDefinitionsRejectsInvalidSchemas(t *testing.T) {
	valid := ChannelDef{ChannelID: 1, DataType: DataTypeADC_RAW_INT16, SampleRate: 256}
	tests := []struct {
		name     string
		channels []ChannelDef
		contains string
	}{
		{name: "duplicate id", channels: []ChannelDef{valid, valid}, contains: "duplicate channel_id"},
		{name: "unsupported type", channels: []ChannelDef{{ChannelID: 1, DataType: DataTypeEVENT, SampleRate: 256}}, contains: "unsupported data_type"},
		{name: "zero rate", channels: []ChannelDef{{ChannelID: 1, DataType: DataTypeADC_RAW_INT16}}, contains: "sample_rate"},
		{name: "non-finite rate", channels: []ChannelDef{{ChannelID: 1, DataType: DataTypeADC_RAW_INT16, SampleRate: math.NaN()}}, contains: "sample_rate"},
		{name: "physical range", channels: []ChannelDef{{ChannelID: 1, DataType: DataTypeADC_RAW_INT16, SampleRate: 256, PhysicalMin: 1, PhysicalMax: 1}}, contains: "physical_max"},
		{name: "digital range", channels: []ChannelDef{{ChannelID: 1, DataType: DataTypeADC_RAW_INT16, SampleRate: 256, DigitalMin: 1, DigitalMax: 1}}, contains: "digital_max"},
		{name: "negative scale", channels: []ChannelDef{{ChannelID: 1, DataType: DataTypeADC_RAW_INT16, SampleRate: 256, ScaleFactor: -1}}, contains: "scale_factor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateChannelDefinitions(tt.channels)
			if err == nil || !strings.Contains(err.Error(), tt.contains) {
				t.Fatalf("error = %v, want containing %q", err, tt.contains)
			}
		})
	}
}
