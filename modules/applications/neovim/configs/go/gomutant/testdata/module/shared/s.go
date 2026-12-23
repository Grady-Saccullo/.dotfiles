package shared

import "sync"

var (
	start sync.Once
	asked = make(chan int)
	told  = make(chan int)
)

// Double is worked out by one goroutine, which whoever asks first starts.
func Double(n int) int {
	start.Do(func() { go serve() })
	asked <- n
	return <-told
}

func serve() {
	for n := range asked {
		if n > 10 {
			told <- n * 2
			continue
		}
		told <- n + n
	}
}

var Table = sync.OnceValue(func() []int { return []int{1, 2} })
