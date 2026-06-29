package search

import (
	"strconv"
	"sort"
	"strings"
)

const maxScore = 340

type candidateScore struct {
	item            AgentSearchItem
	normalizedScore float64
	distinctMatches  int
	capabilityIndex  int
	deprecated       bool
	priority         int
}

func confidenceFor(score int) string {
	n := float64(score) / maxScore
	switch {
	case n >= 0.70:
		return "high"
	case n >= 0.40:
		return "medium"
	default:
		return "low"
	}
}

func scoreRecord(rec AgentRecord, req AgentSearchRequest, queryTokens []string, explain bool) candidateScore {
	if len(rec.Skills) == 0 {
		return scoreAgentLevel(rec, queryTokens, explain)
	}
	best := candidateScore{}
	for skillIndex, skill := range rec.Skills {
		item := AgentSearchItem{
			AgentID:     rec.ID,
			Name:        rec.Name,
			Description: rec.Description,
			Endpoint:    rec.Endpoint,
			URI:         buildAgentURI(rec),
			Capability:  &CapabilityRef{ID: skill.ID, Name: skill.Name},
			Skill:       skill.ID,
		}
		matchedFields := map[string]MatchedField{}
		matchedSet := map[string]struct{}{}
		score := 0

		for _, reqSkill := range req.Skills {
			if normalize(reqSkill) == normalize(skill.ID) {
				score += 100
				item.Matched = append(item.Matched, "skill.id: "+skill.ID)
				matchedSet[normalize(reqSkill)] = struct{}{}
				if explain {
					matchedFields[normalize(reqSkill)] = MatchedField{Fields: []string{"skill[" + itoaIndex(skillIndex) + "].id"}, OriginalToken: skill.ID}
				}
			}
		}
		if score > 100 {
			score = 100
		}

		tagScore := 0
		for _, reqTag := range req.Tags {
			rt := normalize(reqTag)
			for _, tag := range append(rec.Tags, skill.Tags...) {
				if normalize(tag) == rt {
					tagScore += 30
					item.Matched = append(item.Matched, "tag: "+tag)
					matchedSet[rt] = struct{}{}
					if explain {
						matchedFields[rt] = MatchedField{Fields: []string{"skill[" + itoaIndex(skillIndex) + "].tags"}, OriginalToken: tag}
					}
					break
				}
			}
		}
		if tagScore > 120 {
			tagScore = 120
		}
		score += tagScore

		textScore := 0
		for _, token := range queryTokens {
			fields, ok := rec.Document.Tokens[token]
			if !ok {
				continue
			}
			weight := 8
			for field := range fields {
				fs := string(field)
				switch {
				case strings.Contains(fs, ".id") || strings.Contains(fs, ".tags"):
					weight = maxInt(weight, 30)
				case strings.Contains(fs, ".name"):
					weight = maxInt(weight, 20)
				case strings.Contains(fs, ".description"):
					weight = maxInt(weight, 12)
				case strings.Contains(fs, ".searchTerms") || strings.Contains(fs, ".abbreviations"):
					weight = maxInt(weight, 25)
				}
			}
			textScore += weight
			item.Matched = append(item.Matched, "token: "+token)
			matchedSet[token] = struct{}{}
			if explain {
				fieldNames := make([]string, 0, len(fields))
				for field := range fields {
					fieldNames = append(fieldNames, string(field))
				}
				sort.Strings(fieldNames)
				matchedFields[token] = MatchedField{Fields: fieldNames, OriginalToken: rec.Document.OriginalTokens[token]}
			}
		}
		if textScore > 120 {
			textScore = 120
		}
		score += textScore

		item.Score = score
		item.Confidence = confidenceFor(score)
		item.MatchedTokens = sortedKeys(matchedSet)
		item.MissingTokens = missingTokens(queryTokens, matchedSet)
		if explain && len(matchedFields) > 0 {
			item.MatchedFields = matchedFields
		}
		c := candidateScore{
			item:            item,
			normalizedScore: float64(score) / maxScore,
			distinctMatches:  len(item.MatchedTokens),
			capabilityIndex:  skillIndex,
			deprecated:       skill.Deprecated,
			priority:         skill.Priority,
		}
		if betterCandidate(c, best) {
			best = c
		}
	}
	return best
}

func scoreAgentLevel(rec AgentRecord, queryTokens []string, explain bool) candidateScore {
	item := AgentSearchItem{
		AgentID:     rec.ID,
		Name:        rec.Name,
		Description: rec.Description,
		Endpoint:    rec.Endpoint,
		URI:         buildAgentURI(rec),
	}
	matchedFields := map[string]MatchedField{}
	matchedSet := map[string]struct{}{}
	score := 0
	for _, token := range queryTokens {
		fields, ok := rec.Document.Tokens[token]
		if !ok {
			continue
		}
		agentFields := make([]string, 0, len(fields))
		for field := range fields {
			if strings.HasPrefix(string(field), "agent.") {
				agentFields = append(agentFields, string(field))
			}
		}
		if len(agentFields) == 0 {
			continue
		}
		score += 40
		item.Matched = append(item.Matched, "agent token: "+token)
		matchedSet[token] = struct{}{}
		if explain {
			sort.Strings(agentFields)
			matchedFields[token] = MatchedField{Fields: agentFields, OriginalToken: rec.Document.OriginalTokens[token]}
		}
	}
	if score > 120 {
		score = 120
	}
	item.Score = score
	item.Confidence = confidenceFor(score)
	item.MatchedTokens = sortedKeys(matchedSet)
	item.MissingTokens = missingTokens(queryTokens, matchedSet)
	if explain && len(matchedFields) > 0 {
		item.MatchedFields = matchedFields
	}
	return candidateScore{
		item:            item,
		normalizedScore: float64(score) / maxScore,
		distinctMatches:  len(item.MatchedTokens),
	}
}

func betterCandidate(a, b candidateScore) bool {
	if b.item.AgentID == "" {
		return true
	}
	if a.item.Score != b.item.Score {
		return a.item.Score > b.item.Score
	}
	if a.distinctMatches != b.distinctMatches {
		return a.distinctMatches > b.distinctMatches
	}
	if a.deprecated != b.deprecated {
		return !a.deprecated
	}
	if a.priority != b.priority {
		return a.priority > b.priority
	}
	aCapability := capabilityID(a.item.Capability)
	bCapability := capabilityID(b.item.Capability)
	if len(aCapability) != len(bCapability) {
		return len(aCapability) > len(bCapability)
	}
	if aCapability != bCapability {
		return aCapability < bCapability
	}
	return a.item.AgentID < b.item.AgentID
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func missingTokens(tokens []string, matched map[string]struct{}) []string {
	var out []string
	for _, token := range tokens {
		if _, ok := matched[token]; !ok {
			out = append(out, token)
		}
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func capabilityID(capability *CapabilityRef) string {
	if capability == nil {
		return ""
	}
	return capability.ID
}

func itoaIndex(i int) string {
	return strconv.Itoa(i)
}

func mergeCandidates(primary, fuzzy []candidateScore) []candidateScore {
	byAgent := map[string]candidateScore{}
	for _, c := range primary {
		byAgent[c.item.AgentID] = c
	}
	for _, c := range fuzzy {
		if existing, ok := byAgent[c.item.AgentID]; !ok || betterCandidate(c, existing) {
			byAgent[c.item.AgentID] = c
		}
	}
	out := make([]candidateScore, 0, len(byAgent))
	for _, c := range byAgent {
		out = append(out, c)
	}
	return out
}
