package interrupt_handler

import "os"

var FollowDescriptor = followDescriptor

func ClaimLifeline() int {
	fd, _ := claimLifeline()
	return fd
}

func FollowLifeline(file *os.File) *Lifeline {
	return follow(file)
}

func (l *Lifeline) Count() int {
	count, _ := l.status()
	return count
}
