package merge

import "github.com/duongnhatkhoa04/difflikegit/internal/domain"

// BaseScore đánh giá một snapshot có khả năng là tổ tiên chung của `side` tới đâu:
// số dòng của base còn nguyên trong side trừ đi số dòng của base không còn trong side.
// Dùng để gợi ý base khi merge một file .db không có lịch sử chung.
func BaseScore(base, side *domain.Snapshot) int {
	score := 0
	for name, bt := range base.Tables {
		st := side.Table(name)
		if st == nil {
			score -= len(bt.Entries)
			continue
		}
		for k, e := range bt.Entries {
			if se, ok := st.Entries[k]; ok && se.Hash == e.Hash {
				score++
			} else {
				score--
			}
		}
	}
	return score
}
