package runtime

type sessions interface {
	SignInWaits() bool
	LoginWorks()
}

type groups interface {
	Add(pgid int)
	Remove(pgid int)
}
