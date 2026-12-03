package main

import (
	"fmt"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

type dictionaryHit struct{ word, description string }
type lookupIndex map[string][]dictionaryHit
type dictionaryIndexes struct{ forward, reverse lookupIndex }

var dictionaryIndex dictionaryIndexes

func dictionaryKey(word string) string {
	return norm.NFC.String(strings.ToLower(strings.TrimSpace(word)))
}

func buildDictionaryIndex(d dictionary) dictionaryIndexes {
	idx := dictionaryIndexes{lookupIndex{}, lookupIndex{}}
	for category, words := range d {
		for english, entry := range words {
			if !usableEntry(entry) {
				continue
			}
			add := func(index lookupIndex, from, to string) {
				detail := fmt.Sprintf("Dictionary entry [%s]: %s", category, from)
				if entry.Tone != "" {
					detail += " (tone: " + entry.Tone + ")"
				}
				if entry.POS != "" {
					detail += " [" + entry.POS + "]"
				}
				key := dictionaryKey(from)
				index[key] = append(index[key], dictionaryHit{strings.TrimSpace(to), detail})
			}
			add(idx.forward, english, entry.Idoma)
			add(idx.reverse, entry.Idoma, english)
		}
	}
	for _, index := range []lookupIndex{idx.forward, idx.reverse} {
		for key, hits := range index {
			sort.Slice(hits, func(i, j int) bool {
				if hits[i].word == hits[j].word {
					return hits[i].description < hits[j].description
				}
				return hits[i].word < hits[j].word
			})
			unique := hits[:0]
			for _, hit := range hits {
				if len(unique) == 0 || unique[len(unique)-1].word != hit.word {
					unique = append(unique, hit)
				}
			}
			index[key] = unique
		}
	}
	return idx
}
