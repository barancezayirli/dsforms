package store

// AnyTag is the filter that has every message, whatever tags it has or has not.
func AnyTag() TagFilter { return TagFilter{} }
