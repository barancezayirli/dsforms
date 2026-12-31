//go:build !race

package support

// Raced says whether the tests are watched for races, which makes SQLite many times slower.
const Raced = false
