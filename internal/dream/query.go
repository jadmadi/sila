package dream

import (
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jadmadi/sila/internal/store"
)

// TokenizeQueryTerms splits query into normalized search terms while stripping
// standalone boolean operators (OR, AND, NOT), trimming outer punctuation, and
// deduplicating lowercase terms in order of first appearance.
func TokenizeQueryTerms(query string) []string {
	rawTokens := strings.Fields(query)
	if len(rawTokens) == 0 {
		return nil
	}
	type candidate struct {
		lower     string
		isOpLower bool
	}
	var cands []candidate
	hasNonOp := false
	for _, raw := range rawTokens {
		if raw == "OR" || raw == "AND" || raw == "NOT" {
			continue
		}
		trimmed := strings.Trim(raw, "\"'(),;:!?[]{}<>")
		if trimmed == "" || trimmed == "OR" || trimmed == "AND" || trimmed == "NOT" {
			continue
		}
		lower := strings.ToLower(trimmed)
		isOp := lower == "or" || lower == "and" || lower == "not"
		if !isOp {
			hasNonOp = true
		}
		cands = append(cands, candidate{lower: lower, isOpLower: isOp})
	}
	if !hasNonOp {
		return nil
	}
	seen := make(map[string]bool, len(cands))
	var out []string
	for _, c := range cands {
		if c.isOpLower {
			continue
		}
		if seen[c.lower] {
			continue
		}
		seen[c.lower] = true
		out = append(out, c.lower)
	}
	return out
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func containsWordBoundary(haystackLower, needleLower string) bool {
	if needleLower == "" {
		return false
	}
	start := 0
	for start <= len(haystackLower)-len(needleLower) {
		idx := strings.Index(haystackLower[start:], needleLower)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(needleLower)
		leftOK := pos == 0
		if !leftOK {
			prev, _ := utf8.DecodeLastRuneInString(haystackLower[:pos])
			leftOK = !isWordRune(prev)
		}
		rightOK := end == len(haystackLower)
		if !rightOK {
			next, _ := utf8.DecodeRuneInString(haystackLower[end:])
			rightOK = !isWordRune(next)
		}
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
	return false
}

// MatchScore counts how many of terms appear (case-insensitive) in the claim.
// Short ASCII terms (<= 3 bytes) require word-boundary alignment so tokens like
// "or" do not match inside "for", "store", "error", or "worker".
func MatchScore(f store.Fact, terms []string) int {
	claim := strings.ToLower(f.Claim)
	n := 0
	for _, t := range terms {
		tl := strings.ToLower(strings.TrimSpace(t))
		if tl == "" {
			continue
		}
		if len(tl) <= 3 && utf8.RuneCountInString(tl) == len(tl) {
			if containsWordBoundary(claim, tl) {
				n++
			}
			continue
		}
		if strings.Contains(claim, tl) {
			n++
		}
	}
	return n
}

// weightSum maps a corroboration tier to a ranking tiebreak weight.
func weightSum(confidence string) int {
	switch confidence {
	case "invariant":
		return 15
	case "corroborated", "high":
		return 10
	case "grounded", "mid":
		return 5
	default:
		return 2
	}
}

// Weight exposes the tiebreak weight (used by tests/CLI). Kept for compat.
func Weight(confidence string) int { return weightSum(confidence) }

// score ranks claims primarily by term relevance (MatchScore << relevance), so
// a query returns the claims most about its terms. FileRefsExist adds a tiebreak
// bonus and corroboration a small tertiary weight.
func score(f store.Fact, terms []string) int {
	m := MatchScore(f, terms)
	s := m * 1000
	if f.IsInvariant() || f.FileRefsExist || f.Verified {
		s += 200
	}
	s += weightSum(f.Corroboration)
	return s
}

// Rank orders claims best-first. When terms are provided, claims that match none
// of them are dropped. refsExistOnly drops claims whose referenced files do not exist on disk.
func Rank(facts []store.Fact, terms []string, refsExistOnly bool) []store.Fact {
	out := make([]store.Fact, 0, len(facts))
	for _, f := range facts {
		if refsExistOnly && !f.IsInvariant() && !(f.FileRefsExist || f.Verified) {
			continue
		}
		if len(terms) > 0 && MatchScore(f, terms) == 0 {
			continue
		}
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := score(out[i], terms), score(out[j], terms)
		if si != sj {
			return si > sj
		}
		return out[i].FirstSeen > out[j].FirstSeen
	})
	return out
}

// QueryStoreFacts queries claims from the store using FTS5 when available with fallback to in-memory Rank.
func QueryStoreFacts(st *store.Store, terms []string, projectID, tool string, refsExistOnly, staleOnly, factsOnly bool, top int) ([]store.Fact, error) {
	return QueryStoreFactsPaged(st, terms, projectID, tool, refsExistOnly, staleOnly, factsOnly, top, 0)
}

// QueryStoreFactsPaged queries claims with pagination (limit and offset) support.
// Archived and superseded memories are excluded by default.
func QueryStoreFactsPaged(st *store.Store, terms []string, projectID, tool string, refsExistOnly, staleOnly, factsOnly bool, limit, offset int) ([]store.Fact, error) {
	return QueryStoreFactsPagedIncludingArchived(st, terms, projectID, tool, refsExistOnly, staleOnly, factsOnly, limit, offset, false)
}

// QueryStoreFactsPagedIncludingArchived is QueryStoreFactsPaged with an
// explicit opt-in for archived and superseded memories.
func QueryStoreFactsPagedIncludingArchived(st *store.Store, terms []string, projectID, tool string, refsExistOnly, staleOnly, factsOnly bool, limit, offset int, includeArchived bool) ([]store.Fact, error) {
	var excluded map[string]bool
	if !includeArchived {
		if blocked, blockErr := st.NonCurrentMemoryFactIDs(); blockErr == nil {
			excluded = blocked
		}
	}
	return queryStoreFactsPaged(st, terms, projectID, tool, refsExistOnly, staleOnly, factsOnly, limit, offset, excluded)
}

func queryStoreFactsPaged(st *store.Store, terms []string, projectID, tool string, refsExistOnly, staleOnly, factsOnly bool, limit, offset int, excluded map[string]bool) ([]store.Fact, error) {
	if staleOnly {
		refsExistOnly = false
	}
	if len(terms) == 0 {
		var facts []store.Fact
		var err error
		if projectID != "" {
			facts, err = st.FactsByProject(projectID)
		} else {
			facts, err = st.FactsAll()
		}
		if err != nil {
			return nil, err
		}
		facts = store.FilterNonCurrentFacts(facts, excluded)
		if tool != "" {
			facts = filterByTool(facts, tool)
		}
		if factsOnly {
			var onlyFacts []store.Fact
			for _, f := range facts {
				if f.IsFact() {
					onlyFacts = append(onlyFacts, f)
				}
			}
			facts = onlyFacts
		}
		if staleOnly {
			facts = store.FilterStale(facts)
		}
		facts = Rank(facts, nil, refsExistOnly)
		if offset > 0 {
			if offset >= len(facts) {
				return nil, nil
			}
			facts = facts[offset:]
		}
		if limit > 0 && len(facts) > limit {
			facts = facts[:limit]
		}
		return facts, nil
	}

	// Try FTS5 search first
	queryStr := strings.Join(terms, " ")
	ftsFacts, err := st.SearchFactsFTS(queryStr, projectID, refsExistOnly, 0)
	if err == nil && len(ftsFacts) > 0 {
		ftsFacts = store.FilterNonCurrentFacts(ftsFacts, excluded)
		if tool != "" {
			ftsFacts = filterByTool(ftsFacts, tool)
		}
		if factsOnly {
			var onlyFacts []store.Fact
			for _, f := range ftsFacts {
				if f.IsFact() {
					onlyFacts = append(onlyFacts, f)
				}
			}
			ftsFacts = onlyFacts
		}
		if staleOnly {
			ftsFacts = store.FilterStale(ftsFacts)
		}
		ranked := Rank(ftsFacts, terms, refsExistOnly)
		if offset > 0 {
			if offset >= len(ranked) {
				return nil, nil
			}
			ranked = ranked[offset:]
		}
		if limit > 0 && len(ranked) > limit {
			ranked = ranked[:limit]
		}
		return ranked, nil
	}

	// Fallback to in-memory matching across all project facts
	var allFacts []store.Fact
	if projectID != "" {
		allFacts, err = st.FactsByProject(projectID)
	} else {
		allFacts, err = st.FactsAll()
	}
	if err != nil {
		return nil, err
	}
	allFacts = store.FilterNonCurrentFacts(allFacts, excluded)
	if tool != "" {
		allFacts = filterByTool(allFacts, tool)
	}
	if factsOnly {
		var onlyFacts []store.Fact
		for _, f := range allFacts {
			if f.IsFact() {
				onlyFacts = append(onlyFacts, f)
			}
		}
		allFacts = onlyFacts
	}
	if staleOnly {
		allFacts = store.FilterStale(allFacts)
	}
	ranked := Rank(allFacts, terms, refsExistOnly)
	if offset > 0 {
		if offset >= len(ranked) {
			return nil, nil
		}
		ranked = ranked[offset:]
	}
	if limit > 0 && len(ranked) > limit {
		ranked = ranked[:limit]
	}
	return ranked, nil
}

func filterByTool(facts []store.Fact, tool string) []store.Fact {
	out := make([]store.Fact, 0, len(facts))
	for _, f := range facts {
		if slices.Contains(f.Tools, tool) {
			out = append(out, f)
		}
	}
	return out
}
