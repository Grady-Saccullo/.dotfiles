package hang

func Wait(ready bool) {
	if !ready {
		<-make(chan int)
	}
}
