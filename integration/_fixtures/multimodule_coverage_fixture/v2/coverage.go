package coverage

func Score(n int) int {
	if n == 0 {
		return 0
	}
	first := n + 1
	second := first + 1
	return second
}
