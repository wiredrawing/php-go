package wiredrawing

import (
	"strings"
	"sync"

	"github.com/nyaosorg/go-readline-ny"

	"phpgo/highlight"
)

// phpHighlightCache は直近に字句解析した入力文字列のバイト範囲テーブルをキャッシュする。
// go-multiline-ny は 1 回の再描画中にトークン種別ごと（全 13 種別）に FindAllStringIndex を呼び、
// さらにアクティブ行の再描画（spanPattern 経由で csrline==0 のとき先頭 "\n" が付く）でも呼ぶため、
// 2 スロットのキャッシュで同一テキストに対する重複字句解析を防ぐ。
type phpHighlightCache struct {
	mu      sync.Mutex
	entries [2]phpHighlightCacheEntry
	next    int
}

type phpHighlightCacheEntry struct {
	valid bool
	src   string
	spans [highlight.NumTokenKinds][][]int
}

func (c *phpHighlightCache) get(src string, kind highlight.TokenKind) [][]int {
	if len(src) == 0 || isSingleLineMetaCommand(src) {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.entries {
		if c.entries[i].valid && c.entries[i].src == src {
			return c.entries[i].spans[kind]
		}
	}
	spans := highlight.ByteSpans(src)
	c.entries[c.next] = phpHighlightCacheEntry{
		valid: true,
		src:   src,
		spans: spans,
	}
	c.next ^= 1
	return spans[kind]
}

// isSingleLineMetaCommand は :config / :set 等の 1 行メタコマンド入力かを判定する。
// go-multiline-ny の spanPattern は csrline == 0 のとき先頭に "\n" を 1 つ前置するため、
// 先頭の "\n" を最大 1 つ取り除いたうえで単一行かつ ":" 始まりかをチェックする。
func isSingleLineMetaCommand(src string) bool {
	trimmed := strings.TrimPrefix(src, "\n")
	return strings.HasPrefix(trimmed, ":") && !strings.Contains(trimmed, "\n")
}

type phpTokenPattern struct {
	cache *phpHighlightCache
	kind  highlight.TokenKind
}

func (p phpTokenPattern) FindAllStringIndex(s string, _ int) [][]int {
	return p.cache.get(s, p.kind)
}

// NewPHPReadlineHighlights は go-readline-ny / go-multiline-ny 用の
// PHP シンタックスハイライトルール一覧（TUI と同じ字句解析器・256色配色）を返す。
func NewPHPReadlineHighlights() []readline.Highlight {
	cache := &phpHighlightCache{}
	rules := make([]readline.Highlight, 0, highlight.NumTokenKinds-1)
	for k := highlight.TokenKind(1); int(k) < highlight.NumTokenKinds; k++ {
		seq := highlight.TokenANSI(k)
		if seq == "" {
			continue
		}
		rules = append(rules, readline.Highlight{
			Pattern:  phpTokenPattern{cache: cache, kind: k},
			Sequence: seq,
		})
	}
	return rules
}
