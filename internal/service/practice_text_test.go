package service

import "testing"

func TestCompareWords(t *testing.T) {
	cases := []struct {
		name, want, got string
		score           int
		missed          []string
	}{
		{"angka dan tanda baca", "I wake up at seven, usually.", "i wake up at 7 usually", 100, nil},
		{"singkatan", "I'm sure they don't know.", "I am sure they do not know", 100, nil},
		{"satu kata terlewat tidak menggeser sisanya", "We walk to the campus together", "we walk to campus together", 83, []string{"the"}},
		{"kosong", "Hello there", "", 0, []string{"Hello", "there"}},
		{"urutan terbalik tidak dianggap benar", "red car", "car red", 50, []string{"red"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			checks, score := CompareWords(c.want, c.got)
			var missed []string
			for _, w := range checks {
				if !w.OK {
					missed = append(missed, w.Word)
				}
			}
			if score != c.score || len(missed) != len(c.missed) {
				t.Fatalf("score=%d missed=%v, mau %d %v", score, missed, c.score, c.missed)
			}
		})
	}
}

func TestRealCorrections(t *testing.T) {
	text := "Yesterday I go to campus. I am happy."
	got := realCorrections(text, []CorrectionItem{
		{Wrong: "go", Correct: "went"},
		{Wrong: "I am", Correct: "I'm"},     // bukan kesalahan
		{Wrong: "goes", Correct: "went"},    // tidak ada di teks
		{Wrong: "camp", Correct: "college"}, // hanya potongan kata
	})
	if len(got) != 1 || got[0].Correct != "went" {
		t.Fatalf("dapat %+v", got)
	}
	if s := sentenceWith(text, "go"); s != "Yesterday I go to campus." {
		t.Fatalf("kalimat = %q", s)
	}
}

func TestSameText(t *testing.T) {
	if !sameText("I don’t know.", "i do not know") {
		t.Fatal("singkatan harus sama")
	}
	if sameText("its cold", "it's cold") || sameText("", "went") {
		t.Fatal("its/it's dan jawaban kosong harus beda")
	}
}

func TestReviewInterval(t *testing.T) {
	step := 0
	for _, want := range []int{3, 7, 16, 35, 35} {
		var days int
		step, days = nextReview(step, true)
		if days != want {
			t.Fatalf("step %d: %d hari, mau %d", step, days, want)
		}
	}
	if s, days := nextReview(4, false); s != 0 || days != 1 {
		t.Fatalf("salah harus mulai lagi besok, dapat step=%d days=%d", s, days)
	}
}
