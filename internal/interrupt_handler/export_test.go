package interrupt_handler

import "os"

var FollowDescriptor = followDescriptor

func ClaimLifeline() int {
	fd, _, _ := claimLifeline()
	return fd
}

func ClaimLifelinePipes() (int, bool) {
	fd, _, pipes := claimLifeline()
	return fd, pipes
}

func FollowLifeline(file *os.File) *Lifeline {
	return follow(file)
}

func (l *Lifeline) Count() int {
	count, _, _ := l.status()
	return count
}

func (l *Lifeline) SIGTERM() bool {
	_, sigterm, _ := l.status()
	return sigterm
}

func (l *Lifeline) CLIHasExited() bool {
	return l.cliHasExited()
}

func SetTakenLifeline(l *Lifeline) {
	taken.Lock()
	defer taken.Unlock()
	taken.lifeline = l
}
