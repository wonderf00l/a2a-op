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
	for _, rec := range records {
		bestScore := 0
		var bestMatch string
		for queryToken := range longTokenSet(queryTokens) {
			for token := range rec.Document.Tokens {
				if len([]rune(token)) < 4 {
					continue
				}
				similarity := dice3(queryToken, token)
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
	if len(ag) == 0 || len(bg) == 0 {
		return 0
	}
	intersection := 0
	for gram := range ag {
		if _, ok := bg[gram]; ok {
			intersection++
		}
	}
	return float64(2*intersection) / float64(len(ag)+len(bg))
}

func trigrams(s string) map[string]struct{} {
	r := []rune(s)
	out := map[string]struct{}{}
	if len(r) < 3 {
		return out
	}
	for i := 0; i <= len(r)-3; i++ {
		out[string(r[i:i+3])] = struct{}{}
	}
	return out
}
