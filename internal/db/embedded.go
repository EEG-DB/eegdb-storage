package db

import (
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
)

// EmbeddedOptions only exposes settings safe for local applications.
type EmbeddedOptions struct {
	Catalog *meta.Catalog  `json:"-"`
	Options map[string]any `json:"options"`
}

type embeddedConfig struct {
	mu        sync.Mutex
	overrides map[string]bool
	effective Options
}

func OpenEmbedded(path string, cfg EmbeddedOptions) (*Database, error) {
	c := &embeddedConfig{overrides: make(map[string]bool)}
	opts := DefaultOptions()
	opts.DataDir = path
	opts.Catalog = cfg.Catalog
	for k, v := range cfg.Options {
		if err := applySetting(&opts, k, v); err != nil {
			return nil, err
		}
		c.overrides[k] = true
	}
	return openDatabase(opts, c)
}

const compression = "compression"
const window = "max_block_duration_sec"

func (c *embeddedConfig) load(store *meta.Store, o *Options) error {
	for _, key := range []string{compression, window} {
		if c.overrides[key] {
			continue
		}
		raw, err := store.ReadSetting(key)
		if err != nil {
			return err
		}
		if raw != "" {
			if err := applySetting(o, key, raw); err != nil {
				return fmt.Errorf("stored setting: %w", err)
			}
		}
	}
	c.effective = *o
	return nil
}

func applySetting(o *Options, k string, v any) error {
	raw := fmt.Sprint(v)
	n, err := strconv.ParseInt(raw, 10, 64)
	invalid := fmt.Errorf("invalid value for %s: %q", k, raw)
	switch k {
	case compression, "compact_block_codec", "compact_l2_block_codec":
		if raw == "" {
			return invalid
		}
		algo, e := codec.ParseBlockCodec(raw)
		if e != nil {
			return invalid
		}
		switch k {
		case compression:
			o.FlushBlockCodec = algo
		case "compact_block_codec":
			o.CompactBlockCodec = algo
		default:
			o.CompactL2BlockCodec = algo
		}
	case window:
		seconds, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr != nil {
			return invalid
		}
		o.MaxBlockDurationSec = seconds
		return ValidateBlockDuration(seconds)
	case "memtable_size":
		if err != nil || n < 1 {
			return invalid
		}
		o.MemTableSize = n
	case "memtable_count":
		if err != nil || n < 2 || n > 1<<31-1 {
			return invalid
		}
		o.MemTableCount = int(n)
	case "flush_interval", "compaction_interval":
		d, e := time.ParseDuration(raw)
		if e != nil || d < 0 {
			return invalid
		}
		if k == "flush_interval" {
			o.FlushInterval = d
		} else {
			o.CompactionInterval = d
		}
	default:
		return fmt.Errorf("unknown storage setting %q", k)
	}
	return nil
}

func settings(o Options) map[string]any {
	return map[string]any{
		compression:              o.FlushBlockCodec.String(),
		window:                   o.MaxBlockDurationSec,
		"compact_block_codec":    o.CompactBlockCodec.String(),
		"compact_l2_block_codec": o.CompactL2BlockCodec.String(),
		"memtable_size":          o.MemTableSize,
		"memtable_count":         o.MemTableCount,
		"flush_interval":         o.FlushInterval.String(),
		"compaction_interval":    o.CompactionInterval.String(),
	}
}

func (db *Database) EmbeddedSettings() (map[string]any, error) {
	c := db.config
	if c == nil {
		return nil, fmt.Errorf("embedded settings require an embedded store")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return settings(c.effective), nil
}

func (db *Database) ChangeSetting(key string, value any, persist, reset bool) error {
	if key != compression && key != window {
		return fmt.Errorf("only compression and max_block_duration_sec can change after open, got %q", key)
	}
	c := db.config
	if c == nil {
		return fmt.Errorf("embedded settings require an embedded store")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.effective
	if reset {
		value = settings(DefaultOptions())[key]
	}
	if err := applySetting(&next, key, value); err != nil {
		return err
	}
	if persist {
		var stored *string
		if !reset {
			raw := fmt.Sprint(settings(next)[key])
			stored = &raw
		}
		if err := db.store.WriteSetting(key, stored); err != nil {
			return err
		}
	}
	db.memtables.SetFlushPolicy(next.blockMillis(), next.FlushBlockCodec)
	c.effective = next
	return nil
}
