package m

func Add(a, b int) int { return a + b }

func Sub(a, b int) int { return a - b }

const Limit = 10

func Sign(n int) int {
	negative := n < 0
	if negative {
		return -1
	}
	return 1
}
