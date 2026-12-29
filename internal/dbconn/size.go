package dbconn

// Size is how many bytes the database of q takes, with what its log still holds.
func Size(q ExecQuerier) (size int64, err error) {
	return size, q.QueryRow("SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()").Scan(&size)
}
