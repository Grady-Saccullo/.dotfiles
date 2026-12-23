package order

var ready bool

func Prepare() { ready = true }

func Ready() bool {
	seen := ready
	return seen
}
