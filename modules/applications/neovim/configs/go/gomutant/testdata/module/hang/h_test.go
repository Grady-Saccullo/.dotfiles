package hang

import (
	"testing"
	"time"
)

func TestReadyDoesNotWait(t *testing.T) {
	t.Parallel()
	Wait(true)
}

func TestReadyAfterAWhile(t *testing.T) {
	t.Parallel()
	time.Sleep(3 * time.Second)
	Wait(true)
}
