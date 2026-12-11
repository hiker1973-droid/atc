package controller

import (
	"regexp"
	"strings"
)

// fieldSpokenAliases are names pilots use for a field that can't be derived
// from its tower callsign. They are added to towerKeywordAliases' list, so
// "King Hussein Tower" and "H-4 Tower" also match the "[field] tower" check.
//   - Mafraq (OJMF): the role, dashboard and preset card all say King Hussein.
//   - H4 (OJHR): Whisper writes it "H-4" / "H 4".
//   - Bassel Al-Assad (OSLK): the longest word, "al-assad", becomes the
//     primary key, so the first word needs listing; DCS names the field Latakia.
//   - Beirut (OLBA): the airport's own name is Rafic Hariri.
//   - Tbilisi (UGTB): Whisper wrote "Double-Ace" and "To Velocity" on DCS3
//     2026-10-14 and the calls were dropped; DCS names the field Lochini.
//   - Senaki (UGKS): "Snarky Tower" (twice) and "Select Ski traffic" were
//     dropped on DCS3 2026-10-17; "The Naki Raider 306, holding short" on
//     2026-10-20 (Whisper split off the "Se").
//   - Mozdok (XRMF, red side): "Monstar Tower" and "Mazda Ground" were dropped
//     on Day 2026-10-22; "Mazdoc traffic" was heard on blue Command.
//   - Senaki again: "Scooby Tower, Venom 201 reporting 14 miles" and "Sukhoi
//     Tower, Venom 201, clear the active" were dropped on Day 2026-10-27.
var fieldSpokenAliases = map[string][]string{
	"mozdok tower":          {"monstar", "mazda", "mazdoc", "mazdok", "mozdoc", "mozdock", "mosdok", "mozdog"},
	"senaki tower":          {"snarky", "select ski", "senacky", "senaky", "the naki", "naki", "scooby", "sukhoi"},
	"tbilisi tower":         {"tbilissi", "tiblisi", "tibilisi", "t bilisi", "lochini", "double ace", "double-ace", "to velocity"},
	"mafraq tower":          {"king hussein", "hussein"},
	"h4 tower":              {"h 4", "h-4", "h four"},
	"bassel al-assad tower": {"bassel", "basel", "basil", "bassil", "latakia", "lattakia"},
	"beirut tower":          {"beyrouth", "hariri", "rafic hariri"},
}

func extraFieldAliases(towerCallsign string) []string {
	return fieldSpokenAliases[strings.ToLower(towerCallsign)]
}

// fieldTowerOnlyAliases are mishearings too loose to match on their own ("so",
// "photo", "nasa"): they count only directly before "tower", "traffic" or
// "ground", and only as whole words.
//   - Bodo (ENBO): "Photo Tower" (Venom 021 repeatedly, Raider 303), "So
//     Tower" and "Bolo Tower" were ignored on Foothold/Night 2026-12-10.
//   - Evenes (ENEV): "Enneset", "Inneset", "Ennesa" and "NASA Tower", all
//     Venom 207 on Foothold 2026-12-10.
var fieldTowerOnlyAliases = map[string]*regexp.Regexp{
	"bodo tower":   towerOnlyRe("photo", "so", "bolo"),
	"evenes tower": towerOnlyRe("enneset", "inneset", "ennesa", "nasa"),
}

func towerOnlyRe(names ...string) *regexp.Regexp {
	return regexp.MustCompile(`\b(?:` + strings.Join(names, "|") + `)\s+(?:tower|traffic|ground)\b`)
}

// addressedByLooseName reports whether lower holds one of this field's
// tower-only mishearings.
func addressedByLooseName(lower, towerCallsign string) bool {
	re := fieldTowerOnlyAliases[strings.ToLower(towerCallsign)]
	return re != nil && re.MatchString(lower)
}

// activeRunwayRe matches a question about the runway in use ("repeat, active
// runway?", Venom 021 at Bodo 2026-12-10). The words must sit together, so
// "taxi to the active runway" is still a taxi request.
var activeRunwayRe = regexp.MustCompile(`\b(?:repeat|say|confirm|request|what is|what's)[\s,]+(?:the\s+)?active\b|\b(?:which|what) runway is (?:the )?active\b`)

// addressedByFieldName reports whether a transmission opens with this field's
// name, with or without "Tower", allowing for Whisper misspellings:
//
//	"Akrotiri, Raider 331, ready to taxi"      — pilot dropped "Tower"
//	"Acrotari Tower, Raider 331, radar check"  — Whisper misspelt the field
//
// Both went unanswered on Foothold 2026-09-13. Only the opening words count,
// so "...inbound from Akrotiri" is not an address. Misspellings are only
// forgiven against primaryKey; aliases must match exactly, because the PG
// alias lists already hold loose Whisper guesses ("altitude", "helmet").
func addressedByFieldName(lower, primaryKey string, aliases []string) bool {
	words := strings.Fields(nonWordRe.ReplaceAllString(lower, " "))
	if len(words) == 0 {
		return false
	}
	word := func(i int) string {
		if i < len(words) {
			return words[i]
		}
		return ""
	}
	for _, key := range append([]string{primaryKey}, aliases...) {
		key = strings.Join(strings.Fields(nonWordRe.ReplaceAllString(key, " ")), " ")
		switch strings.Count(key, " ") {
		case 0:
			// "Gazi Antep" / "H 4": Whisper sometimes splits a one-word name.
			if word(0) == key || word(0)+word(1) == key {
				return true
			}
		case 1:
			if word(0)+" "+word(1) == key {
				return true
			}
		}
	}

	budget := misspellBudget(len(primaryKey))
	if budget == 0 {
		return false
	}
	if next := word(1); next == "tower" || next == "traffic" || next == "ground" {
		budget++ // the address word confirms what the first word is meant to be
	}
	return levenshtein(word(0), primaryKey) <= budget
}

// misspellBudget is how many single-letter edits a field name of length n may
// take and still count as that field. Short names get none: "H4" vs "H5" is a
// different field, not a typo.
func misspellBudget(n int) int {
	switch {
	case n < 5:
		return 0
	case n < 7:
		return 1
	default:
		return 2
	}
}

// levenshtein is the edit distance between two ASCII strings.
func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
