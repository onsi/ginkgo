package interrupt_handler

import "os"

var ClaimLifeline = claimLifeline
var FollowDescriptor = followDescriptor

func FollowLifeline(file *os.File) *Lifeline {
	return follow(file)
}

func (l *Lifeline) Count() int {
	count, _ := l.status()
	return count
}
