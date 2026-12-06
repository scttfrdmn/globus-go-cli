// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package usage

import (
	"sort"
)

// closeMatches returns the possibilities close to word, as Python's
// difflib.get_close_matches(word, possibilities) (n=3, cutoff=0.6), which
// click uses for its suggestions: at most the 3 with the highest
// SequenceMatcher ratio, which must be at least 0.6, best first (ties
// broken by the greater string).
func closeMatches(word string, possibilities []string) []string {
	type scored struct {
		score float64
		s     string
	}
	var result []scored
	w := []rune(word)
	for _, p := range possibilities {
		if score := ratio([]rune(p), w); score >= 0.6 {
			result = append(result, scored{score, p})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].score != result[j].score {
			return result[i].score > result[j].score
		}
		return result[i].s > result[j].s
	})
	var matches []string
	for i := 0; i < len(result) && i < 3; i++ {
		matches = append(matches, result[i].s)
	}
	return matches
}

// ratio returns difflib.SequenceMatcher(None, a, b).ratio(): twice the
// number of elements in the matching blocks over the total length.
func ratio(a, b []rune) float64 {
	if len(a)+len(b) == 0 {
		return 1
	}
	return 2 * float64(matched(a, b)) / float64(len(a)+len(b))
}

// matched returns the number of elements in SequenceMatcher(None, a,
// b).get_matching_blocks(): the longest matching block (find_longest_match),
// then, recursively, those to its left and to its right.
func matched(a, b []rune) int {
	// b2j maps each element of b to the indices it occurs at. With autojunk,
	// a b of 200 or more elements drops those occurring in over 1% of it.
	b2j := map[rune][]int{}
	for j, r := range b {
		b2j[r] = append(b2j[r], j)
	}
	if n := len(b); n >= 200 {
		ntest := n/100 + 1
		for r, js := range b2j {
			if len(js) > ntest {
				delete(b2j, r)
			}
		}
	}
	total := 0
	queue := [][4]int{{0, len(a), 0, len(b)}}
	for len(queue) > 0 {
		q := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		alo, ahi, blo, bhi := q[0], q[1], q[2], q[3]
		i, j, k := longestMatch(a, b, b2j, alo, ahi, blo, bhi)
		if k == 0 {
			continue
		}
		total += k
		if alo < i && blo < j {
			queue = append(queue, [4]int{alo, i, blo, j})
		}
		if i+k < ahi && j+k < bhi {
			queue = append(queue, [4]int{i + k, ahi, j + k, bhi})
		}
	}
	return total
}

// longestMatch is SequenceMatcher.find_longest_match(alo, ahi, blo, bhi)
// with no junk: the longest block a[i:i+k] == b[j:j+k] in the ranges, the
// earliest in a (then in b) of those, extended over equal neighbours.
func longestMatch(a, b []rune, b2j map[rune][]int, alo, ahi, blo, bhi int) (int, int, int) {
	besti, bestj, bestsize := alo, blo, 0
	j2len := map[int]int{}
	for i := alo; i < ahi; i++ {
		newj2len := map[int]int{}
		for _, j := range b2j[a[i]] {
			if j < blo {
				continue
			}
			if j >= bhi {
				break
			}
			k := j2len[j-1] + 1
			newj2len[j] = k
			if k > bestsize {
				besti, bestj, bestsize = i-k+1, j-k+1, k
			}
		}
		j2len = newj2len
	}
	for besti > alo && bestj > blo && a[besti-1] == b[bestj-1] {
		besti, bestj, bestsize = besti-1, bestj-1, bestsize+1
	}
	for besti+bestsize < ahi && bestj+bestsize < bhi && a[besti+bestsize] == b[bestj+bestsize] {
		bestsize++
	}
	return besti, bestj, bestsize
}
