package chat

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/middleware"
	"9router/proxy/internal/models"
	"9router/proxy/internal/translator"
	"strings"
)

func swapTestConversation(m *prefixMemo, prefix, key string, fp prefixFingerprint) (prefixFingerprint, bool) {
	if fp.conversation == "" {
		fp.conversation = fp.messages
	}
	return m.swapForConversation(prefix, key, fp)
}

func fp(system, tools string) prefixFingerprint {
	return prefixFingerprint{system: system, tools: tools}
}

func TestPrefixMemoTreatsChangedAnchorAsNewConversation(t *testing.T) {
	m := newPrefixMemo(nil)
	m.swap("conn|model|explicit-session", prefixFingerprint{system: "s", tools: "t", messages: "aaaaaaaa" + "bbbbbbbb" + "cccccccc" + "dddddddd"})
	swapTestConversation(m, "conn|model|", "conn|model|anchor", prefixFingerprint{system: "s", tools: "t", messages: "aaaaaaaa" + "bbbbbbbb" + "cccccccc" + "dddddddd"})
	_, ok := swapTestConversation(m, "conn|model|", "conn|model|rewritten-anchor", prefixFingerprint{system: "s", tools: "t", messages: "eeeeeeee" + "bbbbbbbb" + "cccccccc" + "dddddddd"})
	if !ok {
		t.Fatal("unique anchored entry should be recovered")
	}
	if _, ok := m.swap("conn|model|explicit-session", prefixFingerprint{system: "s2", tools: "t2"}); !ok {
		t.Fatal("fallback recovery must not remove or consume an explicit session entry")
	}
	if _, ok := swapTestConversation(m, "conn|model|", "conn|model|original-anchor", prefixFingerprint{system: "s", tools: "t", messages: "xxxxxxxx" + "yyyyyyyy" + "zzzzzzzz" + "wwwwwwww"}); ok {
		t.Fatal("changed first-user anchor without shared sequence must not recover a prior conversation")
	}
	if _, ok := swapTestConversation(m, "conn|model|", "conn|model|rewritten-anchor", prefixFingerprint{system: "s", tools: "t"}); !ok {
		t.Fatal("failed recovery must retain the prior anchored entry")
	}
}

func TestPrefixMemoDoesNotRecoverExplicitSession(t *testing.T) {
	m := newPrefixMemo(nil)
	previous := prefixFingerprint{system: "s", tools: "t", messages: "aaaaaaaabbbbbbbbccccccccdddddddd"}
	m.swap("conn|model|session", previous)
	current := prefixFingerprint{system: "s", tools: "t", messages: "eeeeeeeebbbbbbbbccccccccddddddddffffffff"}
	if _, ok := swapTestConversation(m, "conn|model|", "conn|model|anchor", current); ok {
		t.Fatal("explicit session must not be recovered as an anchored conversation")
	}
	if got, ok := m.swap("conn|model|session", fp("new", "t")); !ok || got.messages != previous.messages {
		t.Fatalf("explicit session changed: ok=%v previous=%+v", ok, got)
	}
}

func TestPrefixMemoFindsFrontRewriteWhenSuffixUniquelyIdentifiesConversation(t *testing.T) {
	m := newPrefixMemo(nil)
	swapTestConversation(m, "conn|model|", "conn|model|original-anchor", prefixFingerprint{system: "s", tools: "t", messages: "aaaaaaaa" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "eeeeeeee", conversation: "aaaaaaaa" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "eeeeeeee"})
	cur := prefixFingerprint{system: "s", tools: "t", messages: "fffffff1" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "eeeeeeee" + "ffffffff", conversation: "fffffff1" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "eeeeeeee" + "ffffffff"}
	prev, ok := swapTestConversation(m, "conn|model|", "conn|model|new-anchor", cur)
	if !ok {
		t.Fatal("unique retained message suffix should identify prior fingerprint")
	}
	if report := cacheBreakReport(60000, 20000, cur, prev, ok); report["cause"] != "history-rewritten" || report["firstMovedIndex"] != 0 {
		t.Errorf("report = %v, want history-rewritten at index 0", report)
	}
}

func TestPrefixMemoDoesNotRecoverMiddleOnlyOverlap(t *testing.T) {
	m := newPrefixMemo(nil)
	swapTestConversation(m, "conn|model|", "conn|model|old", prefixFingerprint{system: "s", tools: "t", conversation: "aaaaaaaa" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "eeeeeeee"})
	current := prefixFingerprint{system: "s", tools: "t", conversation: "ffffffff" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "gggggggg"}
	if _, ok := swapTestConversation(m, "conn|model|", "conn|model|new", current); ok {
		t.Fatal("middle-only overlap must not recover a prior conversation")
	}
	if _, ok := swapTestConversation(m, "conn|model|", "conn|model|old", fp("s", "t")); !ok {
		t.Fatal("failed overlap must retain the prior conversation")
	}
}

func TestPrefixMemoRecoversFrontRewriteWithAppendedTurns(t *testing.T) {
	m := newPrefixMemo(nil)
	previous := "aaaaaaaa" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "gggggggg"
	previousConversation := previous
	swapTestConversation(m, "conn|model|", "conn|model|old-anchor", prefixFingerprint{system: "s", tools: "t", messages: previous, conversation: previousConversation})
	current := "eeeeeeee" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "gggggggg" + "ffffffff"
	currentConversation := current
	prev, ok := swapTestConversation(m, "conn|model|", "conn|model|new-anchor", prefixFingerprint{system: "s", tools: "t", messages: current, conversation: currentConversation})
	if !ok {
		t.Fatal("rewrite plus appended turn should recover previous fingerprint")
	}
	if report := cacheBreakReport(60000, 20000, prefixFingerprint{system: "s", tools: "t", messages: current}, prev, ok); report["cause"] != "history-rewritten" {
		t.Errorf("report = %v, want history-rewritten", report)
	}
}

func TestPrefixMemoLeavesAmbiguousConversationsSeparate(t *testing.T) {
	m := newPrefixMemo(nil)
	m.entries[prefixMemoKeyID{prefixMemoAnchored, "conn|model|anchor-a"}] = prefixMemoEntry{kind: prefixMemoAnchored, fingerprint: prefixFingerprint{system: "s", tools: "t", messages: "aaaaaaaa" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "eeeeeeee", conversation: "aaaaaaaabbbbbbbbccccccccddddddddeeeeeeee", at: time.Now()}}
	m.entries[prefixMemoKeyID{prefixMemoAnchored, "conn|model|anchor-b"}] = prefixMemoEntry{kind: prefixMemoAnchored, fingerprint: prefixFingerprint{system: "s", tools: "t", messages: "ffffffff" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "eeeeeeee", conversation: "ffffffffbbbbbbbbccccccccddddddddeeeeeeee", at: time.Now()}}
	cur := prefixFingerprint{system: "s", tools: "t", messages: "gggggggg" + "bbbbbbbb" + "cccccccc" + "dddddddd" + "eeeeeeee"}
	if _, ok := swapTestConversation(m, "conn|model|", "conn|model|new-anchor", cur); ok {
		t.Fatal("two equally matching conversations must not be associated")
	}
	for _, key := range []string{"conn|model|anchor-a", "conn|model|anchor-b"} {
		if _, ok := m.entries[prefixMemoKeyID{prefixMemoAnchored, key}]; !ok {
			t.Errorf("ambiguous recovery removed %s", key)
		}
	}
}

func TestCacheBreakIgnoresHealthyAndSmallRequests(t *testing.T) {
	if r := cacheBreakReport(50000, 47000, fp("a", "t"), fp("a", "t"), true); r != nil {
		t.Errorf("a 94%% hit must not be reported: %v", r)
	}
	if r := cacheBreakReport(5000, 0, fp("b", "t"), fp("a", "t"), true); r != nil {
		t.Errorf("a small request must not be reported: %v", r)
	}
}

func TestCacheBreakNamesWhatMoved(t *testing.T) {
	cases := []struct {
		name      string
		cur, prev prefixFingerprint
		hasPrev   bool
		want      string
	}{
		{"system moved", fp("new", "t"), fp("old", "t"), true, "system-changed"},
		{"tools moved", fp("s", "new"), fp("s", "old"), true, "tools-changed"},
		{"both moved, system is named first", fp("new", "new"), fp("old", "old"), true, "system-changed"},
		{"prefix same, history cut", fp("s", "t"), fp("s", "t"), true, "history-rewritten"},
		{"no earlier request", fp("s", "t"), prefixFingerprint{}, false, "first-seen"},
	}
	for _, c := range cases {
		r := cacheBreakReport(60000, 20000, c.cur, c.prev, c.hasPrev)
		if r == nil {
			t.Fatalf("%s: no report", c.name)
		}
		if r["cause"] != c.want {
			t.Errorf("%s: cause = %v, want %s", c.name, r["cause"], c.want)
		}
		if r["hitPct"] != 33 {
			t.Errorf("%s: hitPct = %v, want 33", c.name, r["hitPct"])
		}
	}
}

func TestPrefixMemoComparesWithThePreviousRequest(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	m := newPrefixMemo(func() time.Time { return now })
	if _, ok := m.swap("conv", fp("s", "t")); ok {
		t.Fatal("first request must have no previous")
	}
	prev, ok := m.swap("conv", fp("s2", "t"))
	if !ok || prev.system != "s" {
		t.Fatalf("second request must see the first: ok=%v prev=%+v", ok, prev)
	}
	if _, ok := m.swap("other", fp("x", "y")); ok {
		t.Error("another conversation must not see this one")
	}
}

func TestPrefixMemoExpiresAndStaysBounded(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	m := newPrefixMemo(func() time.Time { return now })
	m.swap("conv", fp("s", "t"))
	now = now.Add(cacheBreakMemoTTL + time.Second)
	if _, ok := m.swap("conv", fp("s", "t")); ok {
		t.Error("an expired fingerprint must not be used")
	}
	for i := 0; i < cacheBreakMemoMax+50; i++ {
		m.swap(string(rune('a'+i%26))+time.Duration(i).String(), fp("s", "t"))
	}
	if n := len(m.entries); n > cacheBreakMemoMax {
		t.Errorf("memo holds %d entries, want at most %d", n, cacheBreakMemoMax)
	}
}

// A low hit on a large request must reach the stored record, and the second
// request of the same conversation must be compared with the first.
func TestLogUsageStoresCacheBreakForTheConversation(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	h := NewChatHandler(db.NewRepo(database))
	prev := processPrefixMemo
	processPrefixMemo = newPrefixMemo(nil)
	t.Cleanup(func() { processPrefixMemo = prev })

	first := compositionBody("sys-one", `[{"type":"function"}]`, "a", "b")
	second := compositionBody("sys-two", `[{"type":"function"}]`, "a", "b")
	ctx := handlerutil.WithSessionID(context.Background(), "conv-break")
	info := &UsageLogInfo{Provider: "p", Model: "m", ConnectionID: "conn-break"}

	// 30k prompt with 5k cached: a 17% hit, far below the floor.
	h.LogUsage(ctx, info, &translator.OpenAIUsage{PromptTokens: 30000, CompletionTokens: 5, CachedTokens: 5000}, 50, first, nil)
	// The record id is unix milliseconds plus the model, so two calls in the
	// same millisecond would share an id and the insert would keep only one.
	time.Sleep(2 * time.Millisecond)
	h.LogUsage(ctx, info, &translator.OpenAIUsage{PromptTokens: 30000, CompletionTokens: 5, CachedTokens: 5000}, 50, second, nil)

	rows, err := database.Query(`SELECT data FROM requestDetails WHERE connectionId = 'conn-break' ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var causes []string
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			t.Fatal(err)
		}
		var got struct {
			CacheBreak struct {
				Cause string `json:"cause"`
			} `json:"cacheBreak"`
		}
		if err := json.Unmarshal([]byte(data), &got); err != nil {
			t.Fatal(err)
		}
		causes = append(causes, got.CacheBreak.Cause)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(causes) != 2 || causes[0] != "first-seen" || causes[1] != "system-changed" {
		t.Errorf("stored causes = %v, want [first-seen system-changed]", causes)
	}
}

// The chain is what turns "history-rewritten" into an address: index 0 is the
// front of the conversation (a prune or a rewritten first turn), a larger index
// is a mid-history rewrite, and an unchanged chain means the gateway did not
// break the prefix at all.
func TestFirstMovedMessage(t *testing.T) {
	const h = messageHashLen
	chain := func(parts ...string) string {
		out := ""
		for _, p := range parts {
			out += p
		}
		return out
	}
	tests := []struct {
		name      string
		prev, cur string
		wantIdx   int
		wantOK    bool
	}{
		{"identical", chain("aaaaaaaa", "bbbbbbbb"), chain("aaaaaaaa", "bbbbbbbb"), 0, false},
		{"front moved", chain("aaaaaaaa", "bbbbbbbb"), chain("cccccccc", "bbbbbbbb"), 0, true},
		{"index three moved", chain("a1a1a1a1", "b2b2b2b2", "c3c3c3c3", "d4d4d4d4"), chain("a1a1a1a1", "b2b2b2b2", "c3c3c3c3", "ffffffff"), 3, true},
		{"append only", chain("aaaaaaaa"), chain("aaaaaaaa", "bbbbbbbb"), 0, false},
		{"empty previous", "", chain("aaaaaaaa"), 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, ok := firstMovedMessage(tt.prev, tt.cur)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && idx != tt.wantIdx {
				t.Errorf("index = %d, want %d", idx, tt.wantIdx)
			}
		})
	}
	if h != 8 {
		t.Fatalf("messageHashLen = %d, fixtures are written for 8", h)
	}
}

func TestCacheBreakReportNamesTheFirstMovedMessage(t *testing.T) {
	prev := prefixFingerprint{system: "s", tools: "t", messages: "a1a1a1a1b2b2b2b2c3c3c3c3"}
	cur := prefixFingerprint{system: "s", tools: "t", messages: "a1a1a1a1b2b2b2b2ffffffff"}
	r := cacheBreakReport(60000, 20000, cur, prev, true)
	if r == nil || r["cause"] != "history-rewritten" {
		t.Fatalf("report = %v, want history-rewritten", r)
	}
	if r["firstMovedIndex"] != 2 {
		t.Errorf("firstMovedIndex = %v, want 2", r["firstMovedIndex"])
	}
}

// When every retained hash matches, the gateway forwarded the same prefix and
// naming it a rewrite would send the operator after a bug that is not there.
func TestCacheBreakReportPrefixUnchangedWhenHashesMatch(t *testing.T) {
	same := "a1a1a1a1b2b2b2b2"
	prev := prefixFingerprint{system: "s", tools: "t", messages: same}
	cur := prefixFingerprint{system: "s", tools: "t", messages: same}
	r := cacheBreakReport(60000, 2000, cur, prev, true)
	if r == nil {
		t.Fatal("no report")
	}
	if r["cause"] != "prefix-unchanged" {
		t.Errorf("cause = %v, want prefix-unchanged", r["cause"])
	}
	if _, ok := r["firstMovedIndex"]; ok {
		t.Error("an unchanged chain must not name a moved message")
	}
}

func TestPrefixMemoKeyIsolatesParallelConversationsWithoutSessionID(t *testing.T) {
	tests := []struct {
		name      string
		sessionID string
		connID    string
		model     string
		firstUser string
		want      string
	}{
		{"explicit session id wins", "sess-1", "conn-a", "m", "deadbeef", "sess-1"},
		{"no session id uses firstUser anchor", "", "conn-a", "m", "deadbeef", "conn-a|m|deadbeef"},
		{"no session id and no user message falls back", "", "conn-a", "m", "", "conn-a|m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := prefixMemoKey(tt.sessionID, tt.connID, tt.model, tt.firstUser); got != tt.want {
				t.Errorf("prefixMemoKey() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLogUsageParallelConversationsWithoutSessionIDDoNotCollide(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	h := NewChatHandler(db.NewRepo(database))
	prev := processPrefixMemo
	processPrefixMemo = newPrefixMemo(nil)
	t.Cleanup(func() { processPrefixMemo = prev })

	// Two parallel conversations on the same connection+model without a session ID.
	convA1 := []byte(`{"tools":[{"type":"function"}],"messages":[{"role":"system","content":"sys-build"},{"role":"user","content":"task-alpha"}]}`)
	convB1 := []byte(`{"tools":[{"type":"function"}],"messages":[{"role":"system","content":"sys-reviewer"},{"role":"user","content":"task-beta"}]}`)
	convA2 := []byte(`{"tools":[{"type":"function"}],"messages":[{"role":"system","content":"sys-build-v2"},{"role":"user","content":"task-alpha"},{"role":"assistant","content":"ok"}]}`)
	info := &UsageLogInfo{Provider: "p", Model: "m", ConnectionID: "conn-par"}

	h.LogUsage(context.Background(), info, &translator.OpenAIUsage{PromptTokens: 30000, CompletionTokens: 5, CachedTokens: 5000}, 50, convA1, nil)
	time.Sleep(2 * time.Millisecond)
	h.LogUsage(context.Background(), info, &translator.OpenAIUsage{PromptTokens: 30000, CompletionTokens: 5, CachedTokens: 5000}, 50, convB1, nil)
	time.Sleep(2 * time.Millisecond)
	h.LogUsage(context.Background(), info, &translator.OpenAIUsage{PromptTokens: 30000, CompletionTokens: 5, CachedTokens: 5000}, 50, convA2, nil)

	rows, err := database.Query(`SELECT data FROM requestDetails WHERE connectionId = 'conn-par' ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var causes []string
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			t.Fatal(err)
		}
		var got struct {
			CacheBreak struct {
				Cause string `json:"cause"`
			} `json:"cacheBreak"`
		}
		if err := json.Unmarshal([]byte(data), &got); err != nil {
			t.Fatal(err)
		}
		causes = append(causes, got.CacheBreak.Cause)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// convB1 must be first-seen (not a false system-changed from convA1),
	// while convA2 still detects the real system-changed on convA.
	if len(causes) != 3 || causes[0] != "first-seen" || causes[1] != "first-seen" || causes[2] != "system-changed" {
		t.Errorf("stored causes = %v, want [first-seen first-seen system-changed]", causes)
	}
}

func TestPrefixMemoNamespaceCollision(t *testing.T) {
	m := newPrefixMemo(nil)
	m.swap("scope|anchor", fp("session", "t"))
	if _, ok := swapTestConversation(m, "scope|", "scope|anchor", fp("fallback", "t")); ok {
		t.Fatal("fallback collided with session")
	}
}

func TestPrefixMemoEvictsOnlyOldest(t *testing.T) {
	now := time.Unix(1000, 0)
	m := newPrefixMemo(func() time.Time { return now })
	for i := 0; i < cacheBreakMemoMax; i++ {
		m.swap(time.Duration(i).String(), fp("s", "t"))
		now = now.Add(time.Millisecond)
	}
	m.swap("new", fp("s", "t"))
	if _, ok := m.swap(time.Duration(1).String(), fp("s", "t")); !ok {
		t.Fatal("capacity eviction discarded a recent entry")
	}
}

func TestPrefixMemoCallerScope(t *testing.T) {
	ctxA := context.WithValue(context.Background(), middleware.ApiKeyContextKey, &models.APIKey{ID: "a", Key: "secret-a"})
	ctxB := context.WithValue(context.Background(), middleware.ApiKeyContextKey, &models.APIKey{ID: "b", Key: "secret-b"})
	a, b := prefixMemoScope(ctxA, "conn", "model"), prefixMemoScope(ctxB, "conn", "model")
	if a == b || strings.Contains(a, "secret-a") {
		t.Fatal("caller scopes must differ and never contain secrets")
	}
	m := newPrefixMemo(nil)
	f := prefixFingerprint{system: "s", tools: "t", conversation: "aaaaaaaabbbbbbbbcccccccc"}
	m.swapForConversation(a, a+"old", f)
	if _, ok := m.swapForConversation(b, b+"new", f); ok {
		t.Fatal("recovery crossed caller scope")
	}
	if _, ok := m.swap(a+"session", f); ok {
		t.Fatal("first session unexpectedly found")
	}
	if _, ok := m.swap(b+"session", f); ok {
		t.Fatal("session crossed caller scope")
	}
}

func TestPrefixMemoSystemMessagesDoNotRecoverConversation(t *testing.T) {
	body := func(user string) []byte {
		return []byte(`{"messages":[{"role":"system","content":"s1"},{"role":"developer","content":"s2"},{"role":"system","content":"s3"},{"role":"user","content":"` + user + `"}]}`)
	}
	fingerprint := func(body []byte) prefixFingerprint {
		p := requestComposition(body)["prefix"].(map[string]string)
		return prefixFingerprint{system: p["system"], tools: p["tools"], messages: p["messages"], conversation: p["conversation"]}
	}
	m := newPrefixMemo(nil)
	m.swapForConversation("scope|", "scope|a", fingerprint(body("a")))
	if _, ok := m.swapForConversation("scope|", "scope|b", fingerprint(body("b"))); ok {
		t.Fatal("shared system messages identified unrelated conversations")
	}
}
