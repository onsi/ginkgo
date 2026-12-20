package interrupt_handler

import "io"

var OpenLifeline = openLifeline

func FollowLifeline(r io.Reader) *Lifeline {
	lifeline := newLifeline()
	go lifeline.follow(r)
	return lifeline
}

func (l *Lifeline) Count() int {
	count, _ := l.status()
	return count
}
