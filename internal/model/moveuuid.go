// internal/model/moveuuid.go
package model

import (
	"crypto/md5"
	"fmt"
	"strings"
)

// MoveUUIDFromName derives the deterministic move uuid every client computes
// for pre-uuid moves: MD5-v3 style over "tc-move:" + trimmed lowercase name,
// byte-identical to Kotlin's UUID.nameUUIDFromBytes and the SQL backfill in
// migration 0013.
func MoveUUIDFromName(name string) string {
	h := md5.Sum([]byte("tc-move:" + strings.ToLower(strings.TrimSpace(name))))
	h[6] = (h[6] & 0x0f) | 0x30
	h[8] = (h[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}
