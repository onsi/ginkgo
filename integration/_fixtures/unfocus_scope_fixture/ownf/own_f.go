package ownf

func FIt(text string, args ...any) bool { return len(text) > len(args) }

var _ = FIt("focused", 1)
