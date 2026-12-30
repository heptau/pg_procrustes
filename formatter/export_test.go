package formatter

// Exports for the external tests (package formatter_test).
var (
	TreeDiff    = treeDiff
	CheckOutput = checkOutput
)

// SetCorruptForTest makes the output check see out changed by f (nil: unchanged).
func SetCorruptForTest(f func(string) string) { corruptForTest = f }

// SetUnstableForTest makes every pass change its result by f (nil: unchanged).
func SetUnstableForTest(f func(string) string) { unstableForTest = f }
