package runtime

type sessions interface {
	SignInWaits() bool
	LoginWorks()
}
