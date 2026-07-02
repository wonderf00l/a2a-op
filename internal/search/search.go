package search

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
)

// Request/response types

// TermsRequest — параметры запроса автодополнения (skills / tags).
type TermsRequest struct {
	Q     string
	Limit int
}

// TermsResponse — результат запроса автодополнения.
type TermsResponse struct {
	Skills []string `json:"skills"`
	Tags   []string `json:"tags"`
}

// AgentSearchRequest — параметры полнотекстового/фасетного поиска агентов.
type AgentSearchRequest struct {
	Text     string   `json:"text,omitempty"`
	Skills   []string `json:"skills,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Limit    int      `json:"limit,omitempty"`
	Explain  bool     `json:"explain,omitempty"`
	MinScore float64  `json:"minScore,omitempty"`
}

func (r *AgentSearchRequest) applyDefaults() {
	if r.Limit <= 0 {
		r.Limit = 20
	}
	if r.Limit > 20 {
		r.Limit = 20
	}
	if r.MinScore == 0 {
		r.MinScore = 0.01
	}
	if r.MinScore > 1 {
		r.MinScore = 1
	}
}

const (
	maxSearchTextLength = 500
	maxSearchTokens     = 50
)

type InvalidQueryError struct {
	Code    string
	Message string
}

func (e InvalidQueryError) Error() string {
	return e.Code + ": " + e.Message
}

func validateSearchQuery(req AgentSearchRequest, cfg Config) ([]string, bool, error) {
	// Check text length BEFORE tokenization to fail fast on excessively long input
	if len([]rune(req.Text)) > maxSearchTextLength {
		return nil, false, InvalidQueryError{Code: "INVALID_QUERY", Message: "text exceeds 500 characters"}
	}

	queryTokens := tokenizeWithConfig(req.Text, cfg)

	truncated := false
	if len(queryTokens) > maxSearchTokens {
		queryTokens = queryTokens[:maxSearchTokens]
		truncated = true
	}

	meaningful := len(queryTokens) > 0
	for _, skill := range req.Skills {
		if len(splitIdentifierTokens(skill, cfg)) > 0 {
			meaningful = true
			break
		}
	}
	if !meaningful {
		for _, tag := range req.Tags {
			if len(tokenizeWithConfig(tag, cfg)) > 0 {
				meaningful = true
				break
			}
		}
	}
	if !meaningful {
		return nil, false, InvalidQueryError{Code: "INVALID_QUERY", Message: "query contains only stop words or empty tokens"}
	}

	return queryTokens, truncated, nil
}

// AgentSearchResponse — результаты поиска агентов.
type AgentSearchResponse struct {
	Items       []AgentSearchItem `json:"items"`
	Diagnostics SearchDiagnostics `json:"diagnostics,omitempty"`
}

type SearchDiagnostics struct {
	QueryTokens     []string `json:"queryTokens,omitempty"`
	ZeroResult      bool     `json:"zeroResult"`
	TruncatedTokens bool     `json:"truncatedTokens,omitempty"`
}

type CapabilityRef struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type AgentSearchItem struct {
	AgentID       string                  `json:"agentId"`
	Name          string                  `json:"name"`
	Description   string                  `json:"description,omitempty"`
	Endpoint      string                  `json:"endpoint"`
	URI           string                  `json:"uri,omitempty"`
	Score         int                     `json:"score"`
	Confidence    string                  `json:"confidence,omitempty"`
	Skill         string                  `json:"skill,omitempty"`
	Matched       []string                `json:"matched"`
	MatchedTokens []string                `json:"matchedTokens,omitempty"`
	MissingTokens []string                `json:"missingTokens,omitempty"`
	MatchedFields map[string]MatchedField `json:"matchedFields,omitempty"`
	Capability    *CapabilityRef          `json:"capability,omitempty"`
}

type MatchedField struct {
	Fields        []string `json:"fields"`
	OriginalToken string   `json:"originalToken,omitempty"`
}

// AgentRecord — внутреннее представление агента в поисковом индексе.
type AgentRecord struct {
	ID          string
	RawCardType string
	Version     string
	Name        string
	Description string
	Tags        []string
	Endpoint    string
	Skills      []SkillRef
	Document    SearchableDocument
}

// SkillRef — описание навыка агента.
type SkillRef struct {
	ID                  string
	Name                string
	Description         string
	Tags                []string
	SearchTerms         []string
	Abbreviations       []string
	NegativeSearchTerms []string
	Priority            int
	Deprecated          bool
}

// Service — потокобезопасный поисковый сервис по агентам.
// Индексирует агентов по skill ID и тегам для быстрого автодополнения и фасетного поиска.
type Service struct {
	mu         sync.RWMutex
	agents     map[string]AgentRecord
	skills     map[string]map[string]struct{} // normalized skill ID → множество agent ID
	tags       map[string]map[string]struct{} // normalized tag → множество agent ID
	tokenIndex map[string]map[string]struct{} // token → set of agentIDs
	config     Config
}

// NewService создаёт новый экземпляр Service.
func NewService() *Service {
	return NewServiceWithConfig(DefaultConfig())
}

func NewServiceWithConfig(cfg Config) *Service {
	return &Service{
		agents:     make(map[string]AgentRecord),
		skills:     make(map[string]map[string]struct{}),
		tags:       make(map[string]map[string]struct{}),
		tokenIndex: make(map[string]map[string]struct{}),
		config:     cfg,
	}
}

// UpsertAgent добавляет или обновляет агента в поисковом индексе.
// При обновлении корректно удаляет старые записи индексов перед добавлением новых.
func (s *Service) UpsertAgent(entry v1alpha2.AgentEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := entry.Spec.AgentId

	skills, tags := parseCard(entry.Spec.AgentCard)

	rec := AgentRecord{
		ID:          id,
		RawCardType: entry.Spec.Protocol,
		Version:     entry.Spec.AgentVersion,
		Name:        entry.Spec.Name,
		Description: entry.Spec.Description,
		Endpoint:    buildEndpoint(entry.Spec.Transport),
		Skills:      skills,
	}

	// Aggregate tags from skills
	for _, skill := range rec.Skills {
		tags = append(tags, skill.Tags...)
	}
	// Normalize and deduplicate tags
	var normTags []string
	for _, t := range tags {
		normTags = append(normTags, normalize(t))
	}
	rec.Tags = dedupe(normTags)

	rec.Document = buildSearchableDocument(rec, s.config)

	// Remove old index entries before inserting new ones
	if old, ok := s.agents[id]; ok {
		for _, sk := range old.Skills {
			skID := normalize(sk.ID)
			delete(s.skills[skID], id)
			if len(s.skills[skID]) == 0 {
				delete(s.skills, skID)
			}
		}
		for _, tag := range old.Tags {
			delete(s.tags[tag], id)
			if len(s.tags[tag]) == 0 {
				delete(s.tags, tag)
			}
		}
		for token := range old.Document.Tokens {
			delete(s.tokenIndex[token], id)
			if len(s.tokenIndex[token]) == 0 {
				delete(s.tokenIndex, token)
			}
		}
	}

	// Update agent record and indices
	s.agents[id] = rec
	for _, skill := range rec.Skills {
		skID := normalize(skill.ID)
		if s.skills[skID] == nil {
			s.skills[skID] = make(map[string]struct{})
		}
		s.skills[skID][id] = struct{}{}
	}
	for _, tag := range rec.Tags {
		if s.tags[tag] == nil {
			s.tags[tag] = make(map[string]struct{})
		}
		s.tags[tag][id] = struct{}{}
	}
	for token := range rec.Document.Tokens {
		if s.tokenIndex[token] == nil {
			s.tokenIndex[token] = make(map[string]struct{})
		}
		s.tokenIndex[token][id] = struct{}{}
	}
}

// DeleteAgent удаляет агента из поискового индекса. Нет-оп если агент не найден.
func (s *Service) DeleteAgent(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if rec, ok := s.agents[id]; ok {
		for _, skill := range rec.Skills {
			skID := normalize(skill.ID)
			delete(s.skills[skID], id)
			if len(s.skills[skID]) == 0 {
				delete(s.skills, skID)
			}
		}
		for _, tag := range rec.Tags {
			delete(s.tags[tag], id)
			if len(s.tags[tag]) == 0 {
				delete(s.tags, tag)
			}
		}
		for token := range rec.Document.Tokens {
			delete(s.tokenIndex[token], id)
			if len(s.tokenIndex[token]) == 0 {
				delete(s.tokenIndex, token)
			}
		}
		delete(s.agents, id)
	}
}

// Terms возвращает skills и tags, соответствующие запросу q (автодополнение).
// При пустом q возвращает наиболее популярные термины по убыванию числа агентов.
func (s *Service) Terms(ctx context.Context, req TermsRequest) (TermsResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	q := normalize(req.Q)
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}

	skillMatches := make(map[string]int)
	tagMatches := make(map[string]int)

	if q == "" {
		// Return most popular (by agent count)
		for skill, agents := range s.skills {
			skillMatches[skill] = len(agents)
		}
		for tag, agents := range s.tags {
			tagMatches[tag] = len(agents)
		}
	} else {
		// Lexical search — iterate normalized index keys directly
		for skID, agents := range s.skills {
			if contains(skID, q) {
				skillMatches[skID] = len(agents)
			}
		}
		for tag, agents := range s.tags {
			if contains(tag, q) {
				tagMatches[tag] = len(agents)
			}
		}
	}

	// Sort and limit
	skills := sortByCountDesc(skillMatches, limit)
	tags := sortByCountDesc(tagMatches, limit)

	return TermsResponse{Skills: skills, Tags: tags}, nil
}

// Search выполняет поиск агентов по тексту, skills и tags.
// Хотя бы один из параметров должен быть непустым.
func (s *Service) Search(ctx context.Context, req AgentSearchRequest) (AgentSearchResponse, error) {
	if req.Text == "" && len(req.Skills) == 0 && len(req.Tags) == 0 {
		return AgentSearchResponse{}, fmt.Errorf("INVALID_QUERY: at least one of text/skills/tags required")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var items []AgentSearchItem
	start := time.Now()
	fuzzyUsed := false
	defer func() {
		observeSearch(start, items, fuzzyUsed, len(s.config.ShortTokenWhitelist))
	}()

	req.applyDefaults()
	queryTokens, truncated, err := validateSearchQuery(req, s.config)
	if err != nil {
		return AgentSearchResponse{}, err
	}

	// Build candidate set from token index
	candidateIDs := make(map[string]struct{})

	// If we have text query tokens, use inverted index to filter candidates
	if len(queryTokens) > 0 {
		for _, token := range queryTokens {
			for agentID := range s.tokenIndex[token] {
				candidateIDs[agentID] = struct{}{}
			}
		}
	} else {
		// No text query - consider all agents (for Skills/Tags filters)
		for agentID := range s.agents {
			candidateIDs[agentID] = struct{}{}
		}
	}

	// Score only candidates
	var scored []candidateScore
	for agentID := range candidateIDs {
		rec := s.agents[agentID]
		c := scoreRecord(rec, req, queryTokens, req.Explain)
		if c.item.AgentID == "" || c.item.Score == 0 {
			continue
		}
		if c.normalizedScore < req.MinScore {
			continue
		}
		scored = append(scored, c)
	}
	sort.Slice(scored, func(i, j int) bool {
		return betterCandidate(scored[i], scored[j])
	})
	if shouldRunFuzzy(scored) {
		fuzzyUsed = true
		scored = mergeCandidates(scored, fuzzyCandidates(s.agents, queryTokens, req))
		sort.Slice(scored, func(i, j int) bool { return betterCandidate(scored[i], scored[j]) })
	}
	// Re-apply minScore filter after fuzzy merge
	// Re-filter after fuzzy merge, reusing slice to avoid allocation
	filtered := scored[:0]
	for _, c := range scored {
		if c.normalizedScore >= req.MinScore {
			filtered = append(filtered, c)
		}
	}
	scored = filtered
	if len(scored) > req.Limit {
		scored = scored[:req.Limit]
	}
	items = make([]AgentSearchItem, 0, len(scored))
	for _, c := range scored {
		items = append(items, c.item)
	}
	return AgentSearchResponse{
		Items: items,
		Diagnostics: SearchDiagnostics{
			QueryTokens:     queryTokens,
			ZeroResult:      len(items) == 0,
			TruncatedTokens: truncated,
		},
	}, nil
}

// Helper functions
func parseCard(cardJSON string) ([]SkillRef, []string) {
	var card struct {
		Skills []SkillRef `json:"skills,omitempty"`
		Tags   []string   `json:"tags,omitempty"`
	}
	if cardJSON != "" {
		json.Unmarshal([]byte(cardJSON), &card)
	}
	return card.Skills, card.Tags
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func tokenize(text string) []string {
	return tokenizeWithConfig(text, DefaultConfig())
}

const DefaultAgentVersion = "1.0.0"

func buildEndpoint(t v1alpha2.AgentEntryTransport) string {
	proto := "http"
	path := t.BasePath
	if path == "" {
		path = "/"
	}
	return proto + "://" + t.Host + ":" + strconv.Itoa(int(t.Port)) + path
}

func buildAgentURI(rec AgentRecord) string {
	protocol := rec.RawCardType
	if protocol == "" {
		protocol = "A2A"
	}
	version := rec.Version
	if version == "" {
		version = DefaultAgentVersion
	}
	return fmt.Sprintf("agent://%s/%s/%s", rec.ID, protocol, version)
}

func contains(haystack, needle string) bool {
	return strings.Contains(haystack, needle)
}

func dedupe(slice []string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, v := range slice {
		if !seen[v] {
			seen[v] = true
			result = append(result, v)
		}
	}
	return result
}

func sortByCountDesc(m map[string]int, limit int) []string {
	type kv struct {
		key   string
		count int
	}
	var pairs []kv
	for k, v := range m {
		pairs = append(pairs, kv{k, v})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].count != pairs[j].count {
			return pairs[i].count > pairs[j].count
		}
		return pairs[i].key < pairs[j].key
	})
	var result []string
	for i := 0; i < len(pairs) && i < limit; i++ {
		result = append(result, pairs[i].key)
	}
	return result
}

// stemText applies stemRussian to each token in the text and joins them with spaces.
// Used to normalize agent name/description fields before substring matching.
func stemText(text string) string {
	text = normalize(text)
	var parts []string
	var current []rune
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current = append(current, r)
		} else {
			if len(current) >= 1 {
				parts = append(parts, stemRussian(string(current)))
			}
			current = nil
		}
	}
	if len(current) >= 1 {
		parts = append(parts, stemRussian(string(current)))
	}
	return strings.Join(parts, " ")
}

// stemRussian applies a simplified Russian Porter-like stemmer to a single word.
// It strips reflexive particles, then noun/adjective/verb endings, then derivational suffixes.
// Not linguistically perfect, but normalizes common inflections enough for substring matching:
// "недвижимость" → "недвижим", "недвижимости" → "недвижим", "оценка" → "оценк", "оценку" → "оценк".
func stemRussian(word string) string {
	w := []rune(normalize(word))
	if len(w) < 4 {
		return string(w)
	}

	// Step 1: strip reflexive suffixes ("ся" or "сь")
	if suffixEnds(w, "ся") || suffixEnds(w, "сь") {
		w = w[:len(w)-2]
		if len(w) < 4 {
			return string(w)
		}
	}

	// Step 2: strip noun/adjective/verb endings (longest first)
	endings := []string{
		// plural
		"ями", "ами", "иями", "ев", "ов", "ие", "ье", "иями",
		// genitive singular
		"ого", "его", "ому", "ему", "ыми", "ими",
		// prepositional
		"ах", "ях", "ам", "ям",
		// adjective short
		"ий", "ый", "ой", "ая", "яя", "ое", "ее",
		// verb
		"ить", "еть", "ать", "ять", "уть", "ют", "ишь", "ешь", "ает", "яет",
		// noun endings
		"ие", "ье", "и", "ы", "е", "о", "а", "я", "у", "ю", "ь",
	}
	for _, suf := range endings {
		if suffixEnds(w, suf) && len(w)-len([]rune(suf)) >= 3 {
			w = w[:len(w)-len([]rune(suf))]
			break
		}
	}

	// Step 3: strip derivational suffixes (longest match first)
	derivational := []string{
		"ственн", "ствен", "оват", "овит", "ователь", "ованн", "ован", "ость", "ост", "ест",
		"ествен", "ественн",
	}
	for _, suf := range derivational {
		if suffixEnds(w, suf) && len(w)-len([]rune(suf)) >= 3 {
			w = w[:len(w)-len([]rune(suf))]
			break
		}
	}

	return string(w)
}

// suffixEnds checks if the rune slice ends with the given suffix string.
func suffixEnds(w []rune, suf string) bool {
	sr := []rune(suf)
	if len(w) < len(sr) {
		return false
	}
	for i := 0; i < len(sr); i++ {
		if w[len(w)-len(sr)+i] != sr[i] {
			return false
		}
	}
	return true
}
