package ranker

import (
	"math"
	"sort"
	"strings"

	"github.com/localsearch/cli/internal/query"
	"github.com/localsearch/cli/pkg/types"
)

type BM25Ranker struct {
	K1 float64
	B  float64
}

type IndexReader interface {
	GetPostings(term string) (types.PostingList, bool)
	DocumentCount() int
	AverageDocLength() float64
	GetDocument(docID types.DocID) (*types.Document, bool)
}

func NewBM25() *BM25Ranker {
	return &BM25Ranker{
		K1: 1.2,
		B:  0.75,
	}
}

func (r *BM25Ranker) Score(idx IndexReader, matched []*query.MatchedDoc) []types.SearchResult {
	totalDocs := idx.DocumentCount()
	avgDL := idx.AverageDocLength()
	if avgDL == 0 {
		avgDL = 1
	}

	results := make([]types.SearchResult, 0, len(matched))

	for _, md := range matched {
		doc, ok := idx.GetDocument(md.DocID)
		if !ok {
			continue
		}
		docLen := float64(doc.Length)
		if docLen == 0 {
			docLen = 1
		}

		var score float64
		uniqueTerms := make(map[string]bool)
		for term := range md.MatchedTerms {
			uniqueTerms[term] = true
		}

		for term := range uniqueTerms {
			pl, ok := idx.GetPostings(term)
			if !ok {
				continue
			}
			docFreq := len(pl)
			idf := math.Log(1 + (float64(totalDocs)-float64(docFreq)+0.5)/(float64(docFreq)+0.5))

			var termFreq int
			for _, p := range pl {
				if p.DocID == md.DocID {
					termFreq = p.TermFreq
					break
				}
			}
			if termFreq == 0 {
				continue
			}

			tf := float64(termFreq)
			numerator := tf * (r.K1 + 1)
			denominator := tf + r.K1*(1-r.B+r.B*(docLen/avgDL))
			score += idf * (numerator / denominator)
		}

		results = append(results, types.SearchResult{
			Doc:   doc,
			Score: score,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	return results
}

func BuildFragments(content string, matchedTerms map[string][]int, contextSize int) []types.Fragment {
	if len(matchedTerms) == 0 {
		return nil
	}

	runes := []rune(content)
	tokens := tokenizePositions(content)

	type hit struct {
		tokenIdx int
		term     string
	}
	var hits []hit
	for term := range matchedTerms {
		for i, t := range tokens {
			if t.term == term {
				hits = append(hits, hit{tokenIdx: i, term: term})
			}
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].tokenIdx < hits[j].tokenIdx
	})

	if len(hits) == 0 {
		return nil
	}

	var fragments []types.Fragment
	lastEnd := -1

	for _, h := range hits {
		tok := tokens[h.tokenIdx]
		startToken := h.tokenIdx - contextSize
		if startToken < 0 {
			startToken = 0
		}
		endToken := h.tokenIdx + contextSize
		if endToken >= len(tokens) {
			endToken = len(tokens) - 1
		}

		charStart := tokens[startToken].start
		charEnd := tokens[endToken].end

		if charStart <= lastEnd && len(fragments) > 0 {
			lastFrag := &fragments[len(fragments)-1]
			if charEnd > lastEnd {
				oldText := lastFrag.Text
				extraStart := lastEnd
				if extraStart >= len(runes) {
					extraStart = len(runes) - 1
				}
				if charEnd > len(runes) {
					charEnd = len(runes)
				}
				extra := string(runes[extraStart:charEnd])
				lastFrag.Text = oldText + extra
				lastEnd = charEnd
				hlStart := tok.start - charStart
				hlEnd := tok.end - charStart
				if hlStart < 0 {
					hlStart = 0
				}
				lastFrag.Highlight = append(lastFrag.Highlight, types.Range{
					Start: hlStart, End: hlEnd,
				})
			}
			continue
		}

		if charStart < 0 {
			charStart = 0
		}
		if charEnd > len(runes) {
			charEnd = len(runes)
		}

		fragText := string(runes[charStart:charEnd])
		var highlights []types.Range
		for _, hh := range hits {
			tt := tokens[hh.tokenIdx]
			if tt.start >= charStart && tt.end <= charEnd {
				highlights = append(highlights, types.Range{
					Start: tt.start - charStart,
					End:   tt.end - charStart,
				})
			}
		}
		fragments = append(fragments, types.Fragment{
			Text:      fragText,
			Highlight: highlights,
		})
		lastEnd = charEnd

		if len(fragments) >= 5 {
			break
		}
	}

	return fragments
}

type tokenPos struct {
	term  string
	start int
	end   int
}

func tokenizePositions(text string) []tokenPos {
	var tokens []tokenPos
	var current strings.Builder
	start := -1

	runes := []rune(text)
	i := 0

	for i < len(runes) {
		r := runes[i]

		if isTokenChar(r) {
			if current.Len() == 0 {
				start = i
			}
			current.WriteRune(r)
			i++
			continue
		}

		if current.Len() > 0 {
			tokens = append(tokens, tokenPos{
				term:  strings.ToLower(current.String()),
				start: start,
				end:   i,
			})
			current.Reset()
			start = -1
		}
		i++
	}

	if current.Len() > 0 {
		tokens = append(tokens, tokenPos{
			term:  strings.ToLower(current.String()),
			start: start,
			end:   len(runes),
		})
	}

	return tokens
}

func isTokenChar(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') || r == '_' || r == '-' ||
		(r >= 0x4E00 && r <= 0x9FFF)
}
