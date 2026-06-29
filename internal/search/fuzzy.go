package search

import "sort"

func shouldRunFuzzy(scored []candidateScore) bool {
	if len(scored) == 0 {
		return true
	}
	return scored[0].item.Confidence == "low" || scored[0].normalizedScore < 0.40
}

func fuzzyCandidates(records map[string]AgentRecord, queryTokens []string, req AgentSearchRequest) []candidateScore {
	var out []candidateScore
	longTokens := longTokenSet(queryTokens)
	// Precompute trigrams for all query tokens once (saves ~500 recomputations per agent)
	longTokenTrigrams := make(map[string]map[string]struct{}, len(longTokens))
	for queryToken := range longTokens {
		longTokenTrigrams[queryToken] = trigrams(queryToken)
	}
	for _, rec := range records {
		bestScore := 0
		var bestMatch string
		for queryToken, queryTrigrams := range longTokenTrigrams {
			for token, docTrigrams := range rec.Document.Trigrams {
				similarity := dice3Cached(queryTrigrams, docTrigrams)
				if similarity >= 0.50 {
					bestScore += 10
					bestMatch = "fuzzy: " + queryToken + " ~ " + token
				}
			}
		}
		if bestScore == 0 {
			continue
		}
		if bestScore > 30 {
			bestScore = 30
		}
		c := scoreRecord(rec, req, nil, req.Explain)
		if c.item.AgentID == "" {
			c.item = AgentSearchItem{
				AgentID:     rec.ID,
				Name:        rec.Name,
				Description: rec.Description,
				Endpoint:    rec.Endpoint,
				URI:         buildAgentURI(rec),
			}
			if len(rec.Skills) > 0 {
				c.item.Skill = rec.Skills[0].ID
				c.item.Capability = &CapabilityRef{ID: rec.Skills[0].ID, Name: rec.Skills[0].Name}
			}
		}
		c.item.Score += bestScore
		c.normalizedScore = float64(c.item.Score) / maxScore
		c.item.Confidence = confidenceFor(c.item.Score)
		if c.item.Confidence == "high" {
			c.item.Confidence = "medium"
		}
		c.item.Matched = append(c.item.Matched, bestMatch)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return betterCandidate(out[i], out[j]) })
	return out
}

func longTokenSet(tokens []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, token := range tokens {
		if len([]rune(token)) >= 4 {
			out[token] = struct{}{}
		}
	}
	return out
}

func dice3(a, b string) float64 {
	ag := trigrams(a)
	bg := trigrams(b)
	return dice3Cached(ag, bg)
}

func dice3Cached(queryTrigrams, docTrigrams map[string]struct{}) float64 {
	if len(queryTrigrams) == 0 || len(docTrigrams) == 0 {
		return 0
	}
	intersection := 0
	for gram := range queryTrigrams {
		if _, ok := docTrigrams[gram]; ok {
			intersection++
		}
	}
	return float64(2*intersection) / float64(len(queryTrigrams)+len(docTrigrams))
}
