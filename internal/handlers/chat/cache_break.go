package chat

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync"
	"time"

	"9router/proxy/internal/middleware"
)

const (
	// cacheBreakMinPrompt is the prompt size below which a low hit rate is not
	// worth flagging: small requests never share a prefix with the conversation.
	cacheBreakMinPrompt = 20000
	// cacheBreakHitFloor is the hit rate under which a large request is flagged.
	cacheBreakHitFloor = 0.80
	// cacheBreakMemoMax and cacheBreakMemoTTL bound the per-conversation memory.
	cacheBreakMemoMax = 512
	cacheBreakMemoTTL = 30 * time.Minute
)

// prefixFingerprint is what the previous request of a conversation sent as its
// fixed part: the system messages and the tools definition.
type prefixFingerprint struct {
	system string
	tools  string
	// messages is the ordered chain of per-message hashes (compositionMessageCap
	// at most). It is what lets the report name the first message that moved
	// instead of only saying "history-rewritten".
	messages     string
	conversation string
	at           time.Time
}

type prefixMemoKeyKind uint8

const (
	prefixMemoSession prefixMemoKeyKind = iota
	prefixMemoAnchored
	prefixMemoUnanchored
)

// prefixMemoKeyID keeps key namespaces distinct.
type prefixMemoKeyID struct {
	kind  prefixMemoKeyKind
	value string
}

// prefixMemoEntry stores one conversation fingerprint and its key namespace.
type prefixMemoEntry struct {
	fingerprint prefixFingerprint
	kind        prefixMemoKeyKind
}

// prefixMemo remembers the last fingerprint per conversation so a request can
// be compared with the one before it. A conversation uses the session ID when
// present; otherwise it uses caller, connection, model, and first-user-message
// hash. When that anchor changes, recovery requires a strong unique retained
// message suffix and stable system/tools fingerprints.
type prefixMemo struct {
	mu      sync.Mutex
	entries map[prefixMemoKeyID]prefixMemoEntry
	now     func() time.Time
}

func newPrefixMemo(now func() time.Time) *prefixMemo {
	if now == nil {
		now = time.Now
	}
	return &prefixMemo{entries: make(map[prefixMemoKeyID]prefixMemoEntry), now: now}
}

// swap stores the fingerprint for key and returns the previous one, if any and
// not expired.
func (m *prefixMemo) swap(key string, fp prefixFingerprint) (prefixFingerprint, bool) {
	return m.swapKey(key, fp, prefixMemoSession, "")
}

// swapForConversation finds a unique prior entry by longest shared contiguous
// message sequence after an anchor change. Ambiguous entries stay separate.
func (m *prefixMemo) swapForConversation(prefix, key string, fp prefixFingerprint) (prefixFingerprint, bool) {
	if key == prefix {
		return m.swapKey(key, fp, prefixMemoUnanchored, prefix)
	}
	return m.swapKey(key, fp, prefixMemoAnchored, prefix)
}

func (m *prefixMemo) swapKey(key string, fp prefixFingerprint, kind prefixMemoKeyKind, prefix string) (prefixFingerprint, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	fp.at = now
	mapKey := prefixMemoKeyID{kind, key}
	entry, ok := m.entries[mapKey]
	prev := entry.fingerprint
	if ok && now.Sub(prev.at) > cacheBreakMemoTTL {
		ok = false
	}
	if !ok && prefix != "" {
		var matchedKey prefixMemoKeyID
		bestOverlap := 0
		bestKeys := make(map[prefixMemoKeyID]struct{})
		matchedKeys := make(map[prefixMemoKeyID]prefixFingerprint)
		for candidateKey, candidate := range m.entries {
			if len(candidateKey.value) < len(prefix) || candidateKey.value[:len(prefix)] != prefix || now.Sub(candidate.fingerprint.at) > cacheBreakMemoTTL || candidate.kind != prefixMemoAnchored || candidate.fingerprint.system != fp.system || candidate.fingerprint.tools != fp.tools {
				continue
			}
			overlap := sharedMessageSuffix(candidate.fingerprint.conversation, fp.conversation)
			if overlap < cacheBreakMemoMinSharedSequence {
				continue
			}
			if overlap > bestOverlap {
				bestOverlap = overlap
				bestKeys = map[prefixMemoKeyID]struct{}{candidateKey: {}}
				matchedKeys = map[prefixMemoKeyID]prefixFingerprint{candidateKey: candidate.fingerprint}
			} else if overlap == bestOverlap {
				bestKeys[candidateKey] = struct{}{}
				matchedKeys[candidateKey] = candidate.fingerprint
			}
		}
		if len(bestKeys) == 1 {
			for candidateKey, candidate := range matchedKeys {
				matchedKey, prev = candidateKey, candidate
			}
		}
		ok = len(bestKeys) == 1
		if ok {
			delete(m.entries, matchedKey)
		}
	}
	if _, exists := m.entries[mapKey]; !exists && len(m.entries) >= cacheBreakMemoMax {
		var oldest prefixMemoKeyID
		var oldestAt time.Time
		for k, v := range m.entries {
			if oldestAt.IsZero() || v.fingerprint.at.Before(oldestAt) {
				oldest, oldestAt = k, v.fingerprint.at
			}
		}
		delete(m.entries, oldest)
	}
	m.entries[mapKey] = prefixMemoEntry{fingerprint: fp, kind: kind}
	return prev, ok
}

// processPrefixMemo is the shared memory the chat handler uses.
var processPrefixMemo = newPrefixMemo(nil)

// prefixMemoKey scopes cache-break tracking to one conversation. When the
// client sends a session ID, that ID is authoritative. When it does not,
// anchoring the fallback key on the first user message hash separates parallel
// sessions and subagents sharing (connection, model) while still detecting
// system-changed and tools-changed within the same conversation.
func prefixMemoKey(sessionID, connID, model, firstUser string) string {
	if sessionID != "" {
		return sessionID
	}
	if firstUser != "" {
		return connID + "|" + model + "|" + firstUser
	}
	return connID + "|" + model
}

// prefixMemoScope uses the authenticated key ID, never the masked display key.
// If an authenticated key lacks an ID, hash its secret rather than retaining it.
func prefixMemoScope(ctx context.Context, connID, model string) string {
	caller := "anonymous"
	if key := middleware.AuthenticatedApiKeyFromContext(ctx); key != nil {
		if key.ID != "" {
			caller = "id:" + key.ID
		} else {
			caller = fmt.Sprintf("hash:%x", sha256.Sum256([]byte(key.Key)))
		}
	}
	return fmt.Sprintf("%d:%s%d:%s%d:%s|", len(caller), caller, len(connID), connID, len(model), model)
}

// cacheBreakReport explains a low cache hit on a large request, or returns nil
// when there is nothing to report. It names what moved in the fixed prefix since
// the previous request of the conversation. When nothing moved, the cut is in
// the history: a prune or a compaction rewrote it.
func cacheBreakReport(prompt, cached int, cur prefixFingerprint, prev prefixFingerprint, hasPrev bool) map[string]any {
	if prompt < cacheBreakMinPrompt {
		return nil
	}
	hit := float64(cached) / float64(prompt)
	if hit >= cacheBreakHitFloor {
		return nil
	}
	report := map[string]any{"hitPct": int(hit * 100)}
	switch {
	case !hasPrev:
		report["cause"] = "first-seen"
	case cur.system != prev.system:
		report["cause"] = "system-changed"
	case cur.tools != prev.tools:
		report["cause"] = "tools-changed"
	default:
		report["cause"] = "history-rewritten"
		if idx, ok := firstMovedMessage(prev.messages, cur.messages); ok {
			report["firstMovedIndex"] = idx
		} else if prev.messages != "" && cur.messages != "" {
			// Every retained message hash matches. The gateway forwarded the
			// same fixed prefix, so the cut is past the retained window or the
			// provider dropped the entry (TTL/eviction) — not a rewrite.
			report["cause"] = "prefix-unchanged"
		}
	}
	return report
}

const (
	// messageHashLen is the length of each hash written by messageHash.
	messageHashLen = 8
	// cacheBreakMemoMinSharedSequence is the minimum contiguous overlap used
	// to recover a rewritten anchor, even when later turns were appended.
	cacheBreakMemoMinSharedSequence = 3
)

// sharedMessageSuffix returns the longest sequence ending at the previous
// history's tail that appears contiguously anywhere in current history. The
// prior tail must be retained; a coincidental middle overlap is not identity.
func sharedMessageSuffix(previous, current string) int {
	previousHashes := len(previous) / messageHashLen
	currentHashes := len(current) / messageHashLen
	longest := 0
	for currentEnd := 1; currentEnd <= currentHashes; currentEnd++ {
		length := 0
		for previousEnd := previousHashes; previousEnd > 0 && currentEnd-length > 0; previousEnd-- {
			previousStart := (previousEnd - 1) * messageHashLen
			currentStart := (currentEnd - length - 1) * messageHashLen
			if previous[previousStart:previousStart+messageHashLen] != current[currentStart:currentStart+messageHashLen] {
				break
			}
			length++
		}
		if length > longest {
			longest = length
		}
	}
	return longest
}

// firstMovedMessage returns the zero-based index of the first message whose
// hash differs between the previous request and this one. Index 0 means the
// conversation's front moved (a prune, or a rewritten first turn); a larger
// index is a mid-history rewrite. ok is false when the two chains share every
// entry the shorter of them covers, which means the cut is in the messages past
// compositionMessageCap or in the provider's own cache.
func firstMovedMessage(prev, cur string) (int, bool) {
	n := len(prev)
	if len(cur) < n {
		n = len(cur)
	}
	for i := 0; i+messageHashLen <= n; i += messageHashLen {
		if prev[i:i+messageHashLen] != cur[i:i+messageHashLen] {
			return i / messageHashLen, true
		}
	}
	return 0, false
}
