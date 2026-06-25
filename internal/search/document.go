package search

import "fmt"

type searchableField string

type SearchableDocument struct {
	Tokens         map[string]map[searchableField]struct{}
	OriginalTokens map[string]string
}

func buildSearchableDocument(rec AgentRecord, cfg Config) SearchableDocument {
	doc := SearchableDocument{
		Tokens:         map[string]map[searchableField]struct{}{},
		OriginalTokens: map[string]string{},
	}
	add := func(field searchableField, values ...string) {
		for _, value := range values {
			for _, pair := range tokenizePairsWithConfig(value, cfg) {
				token := pair.Normalized
				if doc.Tokens[token] == nil {
					doc.Tokens[token] = map[searchableField]struct{}{}
				}
				doc.Tokens[token][field] = struct{}{}
				if _, exists := doc.OriginalTokens[token]; !exists {
					doc.OriginalTokens[token] = pair.Original
				}
			}
			for _, token := range splitIdentifierTokens(value, cfg) {
				if doc.Tokens[token] == nil {
					doc.Tokens[token] = map[searchableField]struct{}{}
				}
				doc.Tokens[token][field] = struct{}{}
				if _, exists := doc.OriginalTokens[token]; !exists {
					doc.OriginalTokens[token] = value
				}
			}
		}
	}
	add("agent.id", rec.ID)
	add("agent.name", rec.Name)
	add("agent.description", rec.Description)
	for i, tag := range rec.Tags {
		add(searchableField(fmt.Sprintf("agent.tags[%d]", i)), tag)
	}
	for i, skill := range rec.Skills {
		add(searchableField(fmt.Sprintf("skill[%d].id", i)), skill.ID)
		add(searchableField(fmt.Sprintf("skill[%d].name", i)), skill.Name)
		add(searchableField(fmt.Sprintf("skill[%d].description", i)), skill.Description)
		for j, tag := range skill.Tags {
			add(searchableField(fmt.Sprintf("skill[%d].tags[%d]", i, j)), tag)
		}
		for j, term := range skill.SearchTerms {
			add(searchableField(fmt.Sprintf("skill[%d].searchTerms[%d]", i, j)), term)
		}
		for j, abbr := range skill.Abbreviations {
			add(searchableField(fmt.Sprintf("skill[%d].abbreviations[%d]", i, j)), abbr)
		}
	}
	return doc
}
