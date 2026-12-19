package plain

var Focus = 1

func f(args ...int) int { return len(args) }

func g() int { return f(Focus) }

func h() int { return f(1, Focus, Focus) }
