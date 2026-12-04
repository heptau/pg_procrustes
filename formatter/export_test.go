package formatter

// Exports for the external tests (package formatter_test).
var (
	TreeDiff    = treeDiff
	CheckOutput = checkOutput
)

// SetCorruptForTest makes the output check see out changed by f (nil: unchanged).
func SetCorruptForTest(f func(string) string) { corruptForTest = f }
