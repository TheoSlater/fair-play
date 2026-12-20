package netguard

// AllowDial lets tests reach exactly one local address.
func AllowDial(address string) func() {
	dialHook = func(a string) bool { return a == address }
	return func() { dialHook = nil }
}
