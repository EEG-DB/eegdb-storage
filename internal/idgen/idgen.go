package idgen

import (
	"fmt"
	"sync"

	"github.com/bwmarrin/snowflake"
)

var (
	idGen   *snowflake.Node
	idGenMu sync.Mutex
	idNode  int64
)

// InitIDGenerator initializes the snowflake ID generator.
// nodeID should be unique per server instance (0-1023).
func InitIDGenerator(nodeID int64) error {
	idGenMu.Lock()
	defer idGenMu.Unlock()

	if idGen != nil {
		if idNode == nodeID {
			return nil
		}
		return fmt.Errorf("id generator already initialized with node %d", idNode)
	}
	node, err := snowflake.NewNode(nodeID)
	if err != nil {
		return err
	}
	idGen = node
	idNode = nodeID
	return nil
}

// GenerateStudyID generates a unique study ID using snowflake algorithm.
// Returns a string like "1792181234567892992"
func GenerateStudyID() (string, error) {
	idGenMu.Lock()
	node := idGen
	idGenMu.Unlock()
	if node == nil {
		// Auto-initialize with node 1 if not explicitly initialized
		if err := InitIDGenerator(1); err != nil {
			return "", fmt.Errorf("init id generator: %w", err)
		}
		idGenMu.Lock()
		node = idGen
		idGenMu.Unlock()
	}
	return node.Generate().String(), nil
}
