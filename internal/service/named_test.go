package service

// Named is what a method answers when a write was refused with err, for the tests that write
// to the database beside the methods.
func Named(err error) error { return failed("it", err) }
