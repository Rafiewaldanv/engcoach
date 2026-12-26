package handler

import "testing"

func TestEstimateExamScore(t *testing.T) {
	for _, c := range []struct {
		exam           string
		correct, total int
		want           float64
	}{
		{"ielts_academic", 6, 6, 9}, {"ielts_academic", 3, 6, 4.5}, {"ielts_academic", 0, 6, 1},
		{"toefl_ibt", 5, 5, 30}, {"toefl_ibt", 0, 5, 0}, {"ielts_academic", 0, 0, 0},
	} {
		if got := estimateExamScore(c.exam, c.correct, c.total); got != c.want {
			t.Errorf("%s %d/%d = %v, mau %v", c.exam, c.correct, c.total, got, c.want)
		}
	}
}
