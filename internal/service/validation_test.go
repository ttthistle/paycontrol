package service

import "testing"

func TestValidation(t *testing.T) {
	for _, amount := range []int64{-1, 0, maxAmountMinor + 1} {
		if validAmount(amount) {
			t.Errorf("недопустимая сумма %d принята", amount)
		}
	}
	if !validAmount(1) || !validAmount(maxAmountMinor) {
		t.Error("границы допустимых сумм отклонены")
	}
	for _, date := range []string{"2026-02-29", "2024-2-29", "0000-01-01", "2026-11-28T12:34:00Z"} {
		if validDate(date) {
			t.Errorf("недопустимая дата %s принята", date)
		}
	}
	if !validDate("2024-02-29") {
		t.Error("дата в високосном году отклонена")
	}
}
