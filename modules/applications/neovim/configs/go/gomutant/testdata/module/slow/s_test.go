package slow

import (
	"os"
	"strconv"
	"testing"
	"time"
)

func TestOne(t *testing.T) {
	if One() == 1 {
		return
	}
	_ = os.WriteFile("pid-"+strconv.Itoa(os.Getpid()), nil, 0o600)
	time.Sleep(time.Minute)
}
