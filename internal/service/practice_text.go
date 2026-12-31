package service

import (
	"regexp"
	"strings"
)

type WordCheck struct {
	Word string `json:"word"`
	OK   bool   `json:"ok"`
}

var (
	nonWordChars  = regexp.MustCompile(`[^a-z0-9']+`)
	sentenceSplit = regexp.MustCompile(`[^.!?\n]+[.!?]*`)

	contractions = strings.NewReplacer(
		"won't", "will not", "can't", "can not", "cannot", "can not", "let's", "let us",
		"n't", " not", "'m", " am", "'re", " are", "'ll", " will", "'ve", " have",
	)
	// Whisper menulis angka sebagai digit, sedangkan teks latihan memakai kata.
	digitWords = map[string]string{
		"0": "zero", "1": "one", "2": "two", "3": "three", "4": "four", "5": "five", "6": "six",
		"7": "seven", "8": "eight", "9": "nine", "10": "ten", "11": "eleven", "12": "twelve",
		"13": "thirteen", "14": "fourteen", "15": "fifteen", "16": "sixteen", "17": "seventeen",
		"18": "eighteen", "19": "nineteen", "20": "twenty", "30": "thirty", "40": "forty",
		"50": "fifty", "60": "sixty", "70": "seventy", "80": "eighty", "90": "ninety", "100": "hundred",
	}
)

// normWords menyamakan ejaan yang bunyinya sama: huruf besar, tanda baca, singkatan, dan angka.
func normWords(s string) []string {
	words := strings.Fields(strings.ReplaceAll(plainText(s), "'", ""))
	for i, w := range words {
		if spelled, ok := digitWords[w]; ok {
			words[i] = spelled
		}
	}
	return words
}

func plainText(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "’", "'"))
	return strings.TrimSpace(nonWordChars.ReplaceAllString(contractions.Replace(s), " "))
}

// sameText membedakan apostrof, karena "its" dan "it's" adalah kesalahan tulis yang nyata.
func sameText(a, b string) bool {
	return plainText(a) == plainText(b)
}

// CompareWords menandai kata pada expected yang ikut terucap/tertulis secara berurutan, plus persen benar.
func CompareWords(expected, actual string) ([]WordCheck, int) {
	tokens := strings.Fields(expected)
	var want []string
	var owner []int
	for i, t := range tokens {
		for _, w := range normWords(t) {
			want = append(want, w)
			owner = append(owner, i)
		}
	}
	got := normWords(actual)

	// LCS supaya satu kata yang terlewat tidak menggeser semua kata sesudahnya.
	lcs := make([][]int, len(want)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(got)+1)
	}
	for i := len(want) - 1; i >= 0; i-- {
		for j := len(got) - 1; j >= 0; j-- {
			if want[i] == got[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}

	checks := make([]WordCheck, len(tokens))
	for i, t := range tokens {
		checks[i] = WordCheck{Word: t, OK: true}
	}
	for i, j := 0, 0; i < len(want); {
		switch {
		case j < len(got) && want[i] == got[j]:
			i, j = i+1, j+1
		case j < len(got) && lcs[i][j+1] >= lcs[i+1][j]:
			j++
		default:
			checks[owner[i]].OK = false
			i++
		}
	}
	if len(want) == 0 {
		return checks, 0
	}
	return checks, lcs[0][0] * 100 / len(want)
}

// realCorrections membuang koreksi AI yang tidak mengubah apa pun atau mengutip teks yang tidak ada.
func realCorrections(text string, items []CorrectionItem) []CorrectionItem {
	out := make([]CorrectionItem, 0, len(items))
	for _, it := range items {
		it.Wrong, it.Correct = strings.TrimSpace(it.Wrong), strings.TrimSpace(it.Correct)
		if it.Wrong == "" || it.Correct == "" || sameText(it.Wrong, it.Correct) || sentenceWith(text, it.Wrong) == "" {
			continue
		}
		out = append(out, it)
	}
	return out
}

// sentenceWith mengembalikan kalimat pada text yang memuat potongan part, atau "" bila tidak ada.
func sentenceWith(text, part string) string {
	needle := " " + strings.Join(normWords(part), " ") + " "
	for _, s := range sentenceSplit.FindAllString(text, -1) {
		if strings.Contains(" "+strings.Join(normWords(s), " ")+" ", needle) {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
