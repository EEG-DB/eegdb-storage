package sstable

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"sort"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

type sharedHuffmanModelEntry struct {
	id        uint32
	channelID uint16
	dataType  uint8
	model     *eegcodec.SharedHuffmanModel
	data      []byte
}

func serializeSharedHuffmanModels(models map[uint16]sharedHuffmanModelEntry) ([]byte, error) {
	if len(models) == 0 {
		return nil, nil
	}
	channels := make([]int, 0, len(models))
	for channel := range models {
		channels = append(channels, int(channel))
	}
	sort.Ints(channels)
	out := make([]byte, 8)
	copy(out, "SMD1")
	binary.LittleEndian.PutUint16(out[4:6], uint16(len(channels)))
	for _, channel := range channels {
		entry := models[uint16(channel)]
		if entry.id == 0 || len(entry.data) == 0 || len(entry.data) > 32*1024 {
			return nil, fmt.Errorf("invalid shared Huffman model entry")
		}
		header := make([]byte, modelEntryBytes)
		binary.LittleEndian.PutUint32(header[0:4], entry.id)
		binary.LittleEndian.PutUint16(header[4:6], entry.channelID)
		header[6] = entry.dataType
		binary.LittleEndian.PutUint32(header[8:12], uint32(len(entry.data)))
		out = append(out, header...)
		out = append(out, entry.data...)
	}
	return binary.LittleEndian.AppendUint32(out, crc32.ChecksumIEEE(out)), nil
}

func parseSharedHuffmanModels(data []byte, verify bool) (map[uint32]sharedHuffmanModelEntry, error) {
	if len(data) < 12 || string(data[:4]) != "SMD1" || data[6] != 0 || data[7] != 0 {
		return nil, fmt.Errorf("invalid shared Huffman model dictionary")
	}
	if verify && crc32.ChecksumIEEE(data[:len(data)-4]) != binary.LittleEndian.Uint32(data[len(data)-4:]) {
		return nil, fmt.Errorf("shared Huffman model dictionary CRC mismatch")
	}
	count, position := int(binary.LittleEndian.Uint16(data[4:6])), 8
	models := make(map[uint32]sharedHuffmanModelEntry, count)
	channels := make(map[uint16]bool, count)
	for i := 0; i < count; i++ {
		if position+12 > len(data)-4 {
			return nil, fmt.Errorf("truncated shared Huffman model entry")
		}
		header := data[position : position+12]
		id := binary.LittleEndian.Uint32(header[0:4])
		channelID := binary.LittleEndian.Uint16(header[4:6])
		dataType := header[6]
		length := int(binary.LittleEndian.Uint32(header[8:12]))
		position += 12
		if id == 0 || header[7] != 0 || length < 2 || length > 32*1024 || position+length > len(data)-4 || models[id].id != 0 || channels[channelID] {
			return nil, fmt.Errorf("invalid shared Huffman model entry")
		}
		model, err := eegcodec.ParseSharedHuffmanModel(data[position:position+length], wire.DataType(dataType))
		if err != nil {
			return nil, err
		}
		models[id] = sharedHuffmanModelEntry{id: id, channelID: channelID, dataType: dataType, model: model, data: append([]byte(nil), data[position:position+length]...)}
		channels[channelID] = true
		position += length
	}
	if position != len(data)-4 {
		return nil, fmt.Errorf("shared Huffman model dictionary trailing bytes")
	}
	return models, nil
}
