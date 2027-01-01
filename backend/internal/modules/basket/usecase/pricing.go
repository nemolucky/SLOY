package usecase

// The JSON safe integer limit is stricter than the int64 limit.
const maxSafePrice int64 = 1<<53 - 1

func lineTotal(price int64, quantity int) (int64, bool) {
	if price <= 0 || quantity <= 0 || price > maxSafePrice/int64(quantity) {
		return 0, false
	}
	return price * int64(quantity), true
}

func addAmount(subtotal, line int64) (int64, bool) {
	if line < 0 || subtotal < 0 || subtotal > maxSafePrice-line {
		return 0, false
	}
	return subtotal + line, true
}
