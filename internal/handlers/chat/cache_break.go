package chat

import (
	"sync"
	"time"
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
	messages string
	at       time.Time
}

// prefixMemo remembers the last fingerprint per conversation so a request can
// be compared with the one before it. A conversation is keyed by session ID
// when present, otherwise by connection, model, and first-user-message hash.
// If that anchor changes, a unique prior fingerprint with the longest shared
// message suffix may be recovered; ties remain unassociated to avoid false
// matches between parallel conversations.
type prefixMemoEntry struct {
	fingerprint prefixFingerprint
	kind        prefixMemoKeyKind
}

type prefixMemoKeyKind uint8

const (
	prefixMemoSession prefixMemoKeyKind = iota
	prefixMemoAnchored
	prefixMemoUnanchored
)

type prefixMemo struct {
	mu      sync.Mutex
	entries map[string]prefixMemoEntry
	now     func() time.Time
}

func newPrefixMemo(now func() time.Time) *prefixMemo {
	if now == nil {
		now = time.Now
	}
	return &prefixMemo{entries: make(map[string]prefixMemoEntry), now: now}
}

// swap stores the fingerprint for key and returns the previous one, if any and
// not expired.
func (m *prefixMemo) swap(key string, fp prefixFingerprint) (prefixFingerprint, bool) {
	return m.swapKey(key, fp, prefixMemoSession, "")
}

// swapForConversation finds a unique prior entry by longest shared message
// suffix after an anchor change. Ambiguous entries stay separate.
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
	entry, ok := m.entries[key]
	prev := entry.fingerprint
	if ok && now.Sub(prev.at) > cacheBreakMemoTTL {
		ok = false
	}
	if !ok && prefix != "" {
		matchedKey := ""
		bestSuffix, ambiguous := 0, false
		for candidateKey, candidate := range m.entries {
			if len(candidateKey) < len(prefix) || candidateKey[:len(prefix)] != prefix || now.Sub(candidate.fingerprint.at) > cacheBreakMemoTTL || candidate.kind != prefixMemoAnchored || candidate.fingerprint.system != fp.system || candidate.fingerprint.tools != fp.tools {
				continue
			}
			suffix := commonMessageSuffix(candidate.fingerprint.messages, fp.messages)
			if suffix < cacheBreakMemoMinSharedSuffix {
				continue
			}
			if suffix > bestSuffix {
				matchedKey, prev, bestSuffix, ambiguous = candidateKey, candidate.fingerprint, suffix, false
			} else if suffix > 0 && suffix == bestSuffix {
				ambiguous = true
			}
		}
		ok = matchedKey != "" && !ambiguous
		if ok {
			delete(m.entries, matchedKey)
		}
	}
	if !ok && len(m.entries) >= cacheBreakMemoMax {
		for k, v := range m.entries {
			if now.Sub(v.fingerprint.at) > cacheBreakMemoTTL {
				delete(m.entries, k)
			}
		}
		if len(m.entries) >= cacheBreakMemoMax {
			m.entries = make(map[string]prefixMemoEntry)
		}
	}
	m.entries[key] = prefixMemoEntry{fingerprint: fp, kind: kind}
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

// messageHashLen is the length of each entry in prefixFingerprint.messages, as
// written by messageHash in detail_composition.go.
const (
	messageHashLen                = 8
	cacheBreakMemoMinSharedSuffix = 3
)

// commonMessageSuffix returns the number of trailing message hashes shared by
// two chains. A shared suffix is evidence that a pruned/re-written front still
// belongs to the same conversation; zero is deliberately not enough to guess.
func commonMessageSuffix(a, b string) int {
	count := 0
	for len(a) >= messageHashLen && len(b) >= messageHashLen && a[len(a)-messageHashLen:] == b[len(b)-messageHashLen:] {
		count++
		a = a[:len(a)-messageHashLen]
		b = b[:len(b)-messageHashLen]
	}
	return count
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
